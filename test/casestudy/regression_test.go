package casestudy_test

// Regressões achadas na simulação contra o repositório makershub (dez/2026). Cada caso monta o
// cenário em código e roda o bot inteiro contra o Bitbucket falso, que imita o real nos pontos
// em que o bot errava: o parâmetro state é ignorado quando há q, os PRs trazem o campo draft e
// o hash curto, e a lista de pipelines só devolve a primeira página.

import (
	"crypto/sha1"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/makershub/mergebot/internal/app"
	"github.com/makershub/mergebot/internal/fakebitbucket"
)

var (
	ana    = fakebitbucket.User{UUID: "{ana}", Name: "Ana"}
	bruno  = fakebitbucket.User{UUID: "{bruno}", Name: "Bruno"}
	pushAt = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
)

func hash(seed string) string {
	return fmt.Sprintf("%x", sha1.Sum([]byte(seed)))
}

func head(id int64) string {
	return hash(fmt.Sprintf("pr-%d", id))
}

// readyPR passa em todas as regras assim que tiver um gate verde no topo.
func readyPR(id int64, source, destination string) fakebitbucket.PR {
	return fakebitbucket.PR{
		ID: id, Title: fmt.Sprintf("PR %d (%s)", id, source), State: "OPEN", Author: ana,
		Source: source, Destination: destination, Head: head(id),
		Participants: []fakebitbucket.Participant{{User: bruno, Role: "REVIEWER", Approved: true, State: "approved"}},
		Activity: []fakebitbucket.Activity{
			{Kind: "update", Date: pushAt, Commit: head(id)},
			{Kind: "approval", Date: pushAt.Add(time.Hour), User: bruno},
		},
		ChangedPaths: []string{"src/app/service.go"},
	}
}

// unapprovedPR fica esperando aprovação: serve de pai que ainda não pode entrar.
func unapprovedPR(id int64, source, destination string) fakebitbucket.PR {
	pr := readyPR(id, source, destination)
	pr.Participants[0].Approved = false
	pr.Participants[0].State = ""
	pr.Activity = pr.Activity[:1]
	return pr
}

func mergedPR(id int64, source, destination string) fakebitbucket.PR {
	pr := readyPR(id, source, destination)
	pr.State = "MERGED"
	return pr
}

func greenGate(pr int64, at time.Time) fakebitbucket.Pipeline {
	return fakebitbucket.Pipeline{
		UUID: fmt.Sprintf("g%d", pr), PRID: pr, Commit: head(pr),
		State: "COMPLETED", Result: "SUCCESSFUL", CreatedOn: at,
	}
}

func runLive(t *testing.T, scenario fakebitbucket.Scenario) fakebitbucket.State {
	t.Helper()
	b := newBenchFor(t, scenario, app.ModeLive)
	b.run(rounds)
	state := b.state()
	assertSafetyInvariants(t, state)
	return state
}

func retargets(state fakebitbucket.State) []string {
	out := make([]string, 0)
	for _, w := range state.Writes {
		if w.Kind == "retarget" {
			out = append(out, fmt.Sprintf("#%d->%s", w.PR, w.Branch))
		}
	}
	return out
}

// O Bitbucket ignora state=MERGED quando a consulta tem q, e devolvia o pai ainda aberto. O bot
// trocava o destino do filho para o alvo antes de o pai entrar.
func TestStackChildWaitsWhileParentIsOpen(t *testing.T) {
	state := runLive(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{
			unapprovedPR(1, "stack/a", targetBranch),
			readyPR(2, "stack/b", "stack/a"),
		},
		Pipelines: []fakebitbucket.Pipeline{greenGate(2, pushAt.Add(30*time.Minute))},
	})
	if got := retargets(state); len(got) > 0 {
		t.Fatalf("o pai #1 está aberto, o filho não pode trocar de destino: %v", got)
	}
	assertIDs(t, "merges", writesOf(state, "merge"), nil)
}

// A branch do pai foi reaproveitada: um PR antigo dela já entrou, mas o pai atual está aberto.
func TestReusedParentBranchDoesNotPromoteChild(t *testing.T) {
	state := runLive(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{
			mergedPR(1, "feat/x", targetBranch),
			readyPR(2, "feat/y", "feat/x"),
			unapprovedPR(3, "feat/x", targetBranch),
		},
		Pipelines: []fakebitbucket.Pipeline{greenGate(2, pushAt.Add(30*time.Minute))},
	})
	if got := retargets(state); len(got) > 0 {
		t.Fatalf("a branch feat/x tem o PR #3 aberto, o filho não pode trocar de destino: %v", got)
	}
}

// Quem mergeou o pai mandou-o para outra branch, não para o alvo. O filho vai atrás do pai, e
// não direto para o alvo, onde levaria junto commits que ainda não entraram nele.
func TestChildFollowsParentIntoItsDestination(t *testing.T) {
	state := runLive(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{
			unapprovedPR(1, "stack/base", targetBranch),
			mergedPR(2, "stack/a", "stack/base"),
			readyPR(3, "stack/b", "stack/a"),
		},
		Pipelines: []fakebitbucket.Pipeline{greenGate(3, pushAt.Add(30*time.Minute))},
	})
	if got, want := retargets(state), []string{"#3->stack/base"}; !slices.Equal(got, want) {
		t.Fatalf("trocas de destino: esperava %v, veio %v", want, got)
	}
	assertIDs(t, "merges", writesOf(state, "merge"), nil)
}

// O adaptador não lia o campo draft e mergearia um rascunho pronto.
func TestDraftIsNeverMerged(t *testing.T) {
	draft := readyPR(1, "feat/draft", targetBranch)
	draft.Draft = true
	state := runLive(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{draft},
		Pipelines:    []fakebitbucket.Pipeline{greenGate(1, pushAt.Add(30*time.Minute))},
	})
	assertIDs(t, "merges", writesOf(state, "merge"), nil)
}

// Um rascunho empilhado não é promovido quando o pai entra; a branch do pai precisa continuar
// existindo para ele, mesmo que o pai peça para fechá-la.
func TestParentBranchStaysWhileADraftPointsAtIt(t *testing.T) {
	parent := readyPR(1, "stack/a", targetBranch)
	parent.CloseSourceBranch = true
	child := readyPR(2, "stack/b", "stack/a")
	child.Draft = true
	state := runLive(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{parent, child},
		Pipelines:    []fakebitbucket.Pipeline{greenGate(1, pushAt.Add(30*time.Minute))},
	})
	assertIDs(t, "merges", writesOf(state, "merge"), []int64{1})
	if got := retargets(state); len(got) > 0 {
		t.Errorf("rascunho não é promovido: %v", got)
	}
	assertBranches(t, branchesDeleted(state), nil)
}

// O adaptador só olhava os 50 pipelines mais recentes do repositório. Num repositório movimentado
// o gate verde do topo sai dessa janela em poucos dias.
func TestGateOutsideTheRecentWindowStillCounts(t *testing.T) {
	pipelines := []fakebitbucket.Pipeline{greenGate(1, pushAt.Add(30*time.Minute))}
	for i := range 60 {
		pipelines = append(pipelines, fakebitbucket.Pipeline{
			UUID: fmt.Sprintf("other-%d", i), RefName: fmt.Sprintf("feat/other-%d", i),
			Commit: hash(fmt.Sprintf("other-%d", i)), State: "COMPLETED", Result: "SUCCESSFUL",
			CreatedOn: pushAt.Add(time.Duration(i+1) * time.Hour),
		})
	}
	state := runLive(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{readyPR(1, "feat/busy-repo", targetBranch)},
		Pipelines:    pipelines,
	})
	assertIDs(t, "merges", writesOf(state, "merge"), []int64{1})
}
