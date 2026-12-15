package casestudy_test

// O fluxo de entrada na dev tem duas promessas: a ordem dos PRs nunca se inverte, e o bot nunca
// inicia mais pipelines do que a promoção de uma pilha precisa. Os casos daqui cobrem as duas.

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/makershub/mergebot/internal/adapters/bitbucket"
	"github.com/makershub/mergebot/internal/app"
	"github.com/makershub/mergebot/internal/domain"
	"github.com/makershub/mergebot/internal/fakebitbucket"
)

var gateAt = pushAt.Add(30 * time.Minute)

func gatesStarted(state fakebitbucket.State, pr int64) int {
	started := 0
	for _, kind := range []string{"auto-gate", "trigger-gate"} {
		for _, id := range writesOf(state, kind) {
			if id == pr {
				started++
			}
		}
	}
	return started
}

// O Bitbucket já inicia um pipeline na troca de destino, e o bot iniciava outro por cima.
func TestPromotionStartsExactlyOneGate(t *testing.T) {
	state := runLive(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{
			readyPR(1, "stack/a", targetBranch),
			readyPR(2, "stack/b", "stack/a"),
			readyPR(3, "stack/c", "stack/b"),
		},
		Pipelines: []fakebitbucket.Pipeline{greenGate(1, gateAt), greenGate(2, gateAt), greenGate(3, gateAt)},
	})
	assertIDs(t, "merges", writesOf(state, "merge"), []int64{1, 2, 3})
	for _, pr := range []int64{2, 3} {
		if got := gatesStarted(state, pr); got != 1 {
			t.Errorf("a promoção do PR #%d deveria custar 1 pipeline, custou %d", pr, got)
		}
	}
}

// O destino do filho já é a dev, mas o único pipeline verde dele rodou contra a branch do pai.
func TestGateAgainstAnotherDestinationDoesNotCount(t *testing.T) {
	gate := greenGate(1, gateAt)
	gate.Destination = "stack/a"
	state := runLive(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{readyPR(1, "stack/b", targetBranch)},
		Pipelines:    []fakebitbucket.Pipeline{gate},
	})
	assertIDs(t, "merges", writesOf(state, "merge"), nil)
	if body := commentOn(state, 1); !strings.Contains(body, "`stack/a`") {
		t.Errorf("o comentário deveria dizer contra qual destino o gate rodou, veio:\n%s", body)
	}
}

// Um pipeline custom rodado à mão na mesma branch não prova o PR, mesmo verde e mais recente.
func TestManualPipelineIsNotTheGate(t *testing.T) {
	red := greenGate(1, gateAt)
	red.Result, red.FailedStep = "FAILED", "testes"
	state := runLive(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{readyPR(1, "feat/x", targetBranch)},
		Pipelines: []fakebitbucket.Pipeline{red, {
			UUID: "manual", RefName: "feat/x", Selector: "dev-image", Commit: head(1),
			State: "COMPLETED", Result: "SUCCESSFUL", CreatedOn: gateAt.Add(time.Hour),
		}},
	})
	assertIDs(t, "merges", writesOf(state, "merge"), nil)
}

// O #2 nasceu da branch do #1 e alguém o apontou direto para a dev. Mergeá-lo antes levaria junto
// os commits do #1, que ninguém aprovou.
func TestPullRequestCarryingAnotherOneWaitsForIt(t *testing.T) {
	carrier := readyPR(2, "stack/b", targetBranch)
	carrier.Commits = []string{head(2), head(1)}
	scenario := fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{unapprovedPR(1, "stack/a", targetBranch), carrier},
		Pipelines:    []fakebitbucket.Pipeline{greenGate(1, gateAt), greenGate(2, gateAt)},
	}
	state := runLive(t, scenario)
	assertIDs(t, "merges", writesOf(state, "merge"), nil)
	if body := commentOn(state, 2); !strings.Contains(body, "#1") {
		t.Errorf("o comentário deveria apontar o PR #1, veio:\n%s", body)
	}

	scenario.PullRequests[0] = readyPR(1, "stack/a", targetBranch)
	assertIDs(t, "merges com o #1 aprovado", writesOf(runLive(t, scenario), "merge"), []int64{1, 2})
}

// Duas branches no mesmo commit levam exatamente a mesma coisa: nenhuma espera a outra.
func TestTwinPullRequestsDoNotBlockEachOther(t *testing.T) {
	toDev, toMain := readyPR(1, "feat/x", targetBranch), readyPR(2, "feat/x", "main")
	toMain.Head = head(1)
	state := runLive(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{toDev, toMain},
		Pipelines:    []fakebitbucket.Pipeline{greenGate(1, gateAt)},
	})
	assertIDs(t, "merges", writesOf(state, "merge"), []int64{1})
}

// Enquanto o gate contra a dev roda, o verde antigo, contra a branch do pai, não libera o merge.
func TestPromotedChildWaitsForItsNewGate(t *testing.T) {
	b := newBenchFor(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{readyPR(1, "stack/a", targetBranch), readyPR(2, "stack/b", "stack/a")},
		Pipelines:    []fakebitbucket.Pipeline{greenGate(1, gateAt), greenGate(2, gateAt)},
		GateSeconds:  8 * 60,
	}, app.ModeLive)
	b.run(8)
	assertIDs(t, "merges com o gate rodando", writesOf(b.state(), "merge"), []int64{1})
	b.run(3)
	state := b.state()
	assertIDs(t, "merges com o gate verde", writesOf(state, "merge"), []int64{1, 2})
	assertSafetyInvariants(t, state)
}

// Sem pipeline automático, o PR promovido ficaria parado para sempre. O bot espera a plataforma e
// só então inicia o gate, uma vez.
func TestBotStartsTheGateWhenThePlatformDoesNot(t *testing.T) {
	b := newBenchFor(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{readyPR(1, "stack/a", targetBranch), readyPR(2, "stack/b", "stack/a")},
		Pipelines:    []fakebitbucket.Pipeline{greenGate(1, gateAt), greenGate(2, gateAt)},
		NoAutoGate:   true,
		GateSeconds:  8 * 60,
	}, app.ModeLive)
	b.run(2)
	assertIDs(t, "gates do bot antes da espera", writesOf(b.state(), "trigger-gate"), nil)
	b.run(18)
	state := b.state()
	assertIDs(t, "gates do bot", writesOf(state, "trigger-gate"), []int64{2})
	assertIDs(t, "merges", writesOf(state, "merge"), []int64{1, 2})
	assertSafetyInvariants(t, state)
}

// hookedReader chama onCommits logo depois de o bot listar os commits, o último passo antes de ele
// reler o PR, e pode falhar a listagem de PRs abertos depois que algum PR entrou.
type hookedReader struct {
	*bitbucket.Client
	onCommits     func()
	failOnceAfter func() bool
}

func (r *hookedReader) Commits(ctx context.Context, id domain.PRID) ([]domain.SHA, error) {
	commits, err := r.Client.Commits(ctx, id)
	if r.onCommits != nil {
		r.onCommits()
	}
	return commits, err
}

func (r *hookedReader) OpenPullRequests(ctx context.Context) ([]domain.PullRequest, error) {
	if r.failOnceAfter != nil && r.failOnceAfter() {
		r.failOnceAfter = nil
		return nil, errBitbucketDown
	}
	return r.Client.OpenPullRequests(ctx)
}

var errBitbucketDown = errors.New("o Bitbucket caiu")

// Um push chega quando o bot já decidiu o merge. O topo novo não foi aprovado nem testado.
func TestPushInTheMiddleOfTheMergeStopsIt(t *testing.T) {
	var b *bench
	b = newBenchReading(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{readyPR(1, "feat/x", targetBranch)},
		Pipelines:    []fakebitbucket.Pipeline{greenGate(1, gateAt)},
	}, app.ModeLive, 0, func(client *bitbucket.Client) app.PullRequestReader {
		return &hookedReader{Client: client, onCommits: func() { b.fake.Push(1, hash("push no meio")) }}
	})
	b.run(rounds)
	assertIDs(t, "merges", writesOf(b.state(), "merge"), nil)
}

// O merge entrou e o Bitbucket caiu logo depois. O registro do merge não pode se perder, e o filho
// tem de subir na varredura seguinte.
func TestMergeIsRecordedEvenIfThePromotionFails(t *testing.T) {
	var b *bench
	b = newBenchReading(t, fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{readyPR(1, "stack/a", targetBranch), readyPR(2, "stack/b", "stack/a")},
		Pipelines:    []fakebitbucket.Pipeline{greenGate(1, gateAt), greenGate(2, gateAt)},
	}, app.ModeLive, 0, func(client *bitbucket.Client) app.PullRequestReader {
		return &hookedReader{Client: client, failOnceAfter: func() bool { return len(writesOf(b.state(), "merge")) > 0 }}
	})
	if err := b.reconciler.Reconcile(context.Background(), 1); !errors.Is(err, errBitbucketDown) {
		t.Fatalf("a queda deveria aparecer para o worker tentar de novo, veio %v", err)
	}
	if got := b.results(1); !slices.Equal(got, []app.Result{app.ResultMerged}) {
		t.Fatalf("o merge do PR #1 deveria estar registrado, veio %v", got)
	}
	b.run(rounds)
	assertIDs(t, "merges", writesOf(b.state(), "merge"), []int64{1, 2})
}

// activePeak é o maior número de pipelines rodando ao mesmo tempo no instante em que um começa.
func activePeak(pipelines []fakebitbucket.Pipeline) int {
	peak := 0
	for _, started := range pipelines {
		active := 0
		for _, p := range pipelines {
			if !p.CreatedOn.After(started.CreatedOn) && p.FinishesOn.After(started.CreatedOn) {
				active++
			}
		}
		peak = max(peak, active)
	}
	return peak
}

func wideStack(children int) fakebitbucket.Scenario {
	scenario := fakebitbucket.Scenario{
		PullRequests: []fakebitbucket.PR{readyPR(1, "stack/base", targetBranch)},
		Pipelines:    []fakebitbucket.Pipeline{greenGate(1, gateAt)},
		GateSeconds:  8 * 60,
	}
	scenario.PullRequests[0].CloseSourceBranch = true
	for i := range children {
		id := int64(i + 2)
		scenario.PullRequests = append(scenario.PullRequests, readyPR(id, fmt.Sprintf("stack/filho-%d", id), "stack/base"))
		scenario.Pipelines = append(scenario.Pipelines, greenGate(id, gateAt))
	}
	return scenario
}

// Um pai com seis filhos inundava as máquinas de uma vez. Com limite, eles sobem aos poucos, do mais
// antigo ao mais novo, e a branch do pai só some quando o último sai dela.
func TestChildrenAreReleasedAsMachinesFreeUp(t *testing.T) {
	const children, limit = 6, 2
	free := newLimitedBench(t, wideStack(children), app.ModeLive, 0)
	free.run(60)
	if peak := activePeak(free.state().Scenario.Pipelines); peak != children {
		t.Fatalf("sem limite, o pico deveria ser %d, foi %d", children, peak)
	}

	b := newLimitedBench(t, wideStack(children), app.ModeLive, limit)
	b.run(2)
	if body := commentOn(b.state(), 7); !strings.Contains(body, "vaga nas máquinas") {
		t.Errorf("o PR #7 deveria dizer que espera vaga, veio:\n%s", body)
	}
	assertBranches(t, branchesDeleted(b.state()), nil)
	b.run(60)
	state := b.state()
	if peak := activePeak(state.Scenario.Pipelines); peak != limit {
		t.Errorf("pico de pipelines: esperava %d, veio %d", limit, peak)
	}
	assertIDs(t, "promoções", writesOf(state, "retarget"), []int64{2, 3, 4, 5, 6, 7})
	assertIDs(t, "merges", writesOf(state, "merge"), []int64{1, 2, 3, 4, 5, 6, 7})
	assertBranches(t, branchesDeleted(state), []string{"stack/base"})
	assertSafetyInvariants(t, state)
}

// Um pipeline pesado de outra pessoa já ocupa as máquinas: o bot não põe mais carga em cima.
func TestOtherPipelinesCountTowardsTheLimit(t *testing.T) {
	scenario := wideStack(1)
	busyUntil := time.Date(2026, 12, 6, 9, 30, 0, 0, time.UTC)
	scenario.Pipelines = append(scenario.Pipelines, fakebitbucket.Pipeline{
		UUID: "pesado", RefName: "main", Selector: "full-validation", Commit: hash("main"),
		State: "COMPLETED", Result: "SUCCESSFUL", CreatedOn: busyUntil.Add(-40 * time.Minute), FinishesOn: busyUntil,
	})
	b := newLimitedBench(t, scenario, app.ModeLive, 1)
	b.run(29)
	assertIDs(t, "promoções com a máquina ocupada", writesOf(b.state(), "retarget"), nil)
	b.run(15)
	assertIDs(t, "promoções com a máquina livre", writesOf(b.state(), "retarget"), []int64{2})
	assertIDs(t, "merges", writesOf(b.state(), "merge"), []int64{1, 2})
}

// Sorteia florestas de PRs, com pais sem aprovação e filhos que alguém apontou à mão para a dev, e
// confere as duas promessas do fluxo em todas: ninguém entra antes de quem carrega, e os
// pipelines que o bot causa nunca passam do limite nem se repetem.
func TestRandomForestsKeepOrderAndLoad(t *testing.T) {
	const seeds = 300
	for seed := range uint64(seeds) {
		rng := rand.New(rand.NewPCG(seed, 7))
		limit := 1 + rng.IntN(3)
		scenario, ancestors, ready := randomForest(rng)
		b := newLimitedBench(t, scenario, app.ModeLive, limit)
		b.run(12 * len(scenario.PullRequests))
		state := b.state()
		assertSafetyInvariants(t, state)

		merged := map[int64]bool{}
		for _, id := range writesOf(state, "merge") {
			for _, ancestor := range ancestors[id] {
				if !merged[ancestor] {
					t.Errorf("seed %d: o PR #%d entrou antes do #%d, que ele carrega", seed, id, ancestor)
				}
			}
			merged[id] = true
		}
		for _, pr := range scenario.PullRequests {
			canEnter := ready[pr.ID] && !slices.ContainsFunc(ancestors[pr.ID], func(id int64) bool { return !ready[id] })
			if merged[pr.ID] != canEnter {
				t.Errorf("seed %d: PR #%d mergeado=%v, esperava %v", seed, pr.ID, merged[pr.ID], canEnter)
			}
			if started := gatesStarted(state, pr.ID); started > 1 {
				t.Errorf("seed %d: o PR #%d custou %d pipelines", seed, pr.ID, started)
			}
		}
		if peak := activePeak(state.Scenario.Pipelines); peak > limit {
			t.Errorf("seed %d: pico de %d pipelines com limite %d", seed, peak, limit)
		}
		if t.Failed() {
			return
		}
	}
}

func randomForest(rng *rand.Rand) (fakebitbucket.Scenario, map[int64][]int64, map[int64]bool) {
	scenario := fakebitbucket.Scenario{GateSeconds: 8 * 60}
	ancestors, ready := map[int64][]int64{}, map[int64]bool{}
	branch := func(id int64) string { return fmt.Sprintf("feat/%d", id) }
	size := 3 + rng.IntN(7)
	// Os ids são embaralhados: um filho pode ser mais antigo que o pai, como depois de um rebase.
	order := rng.Perm(size)
	for i, n := range order {
		id, destination := int64(n+1), targetBranch
		if i > 0 && rng.IntN(3) > 0 {
			parent := int64(order[rng.IntN(i)] + 1)
			ancestors[id] = append([]int64{parent}, ancestors[parent]...)
			if rng.IntN(5) > 0 {
				destination = branch(parent)
			}
		}
		ready[id] = rng.IntN(6) > 0
		pr := unapprovedPR(id, branch(id), destination)
		if ready[id] {
			pr = readyPR(id, branch(id), destination)
		}
		pr.CloseSourceBranch = rng.IntN(2) == 0
		pr.Commits = []string{head(id)}
		for _, ancestor := range ancestors[id] {
			pr.Commits = append(pr.Commits, head(ancestor))
		}
		scenario.PullRequests = append(scenario.PullRequests, pr)
		scenario.Pipelines = append(scenario.Pipelines, greenGate(id, gateAt))
	}
	return scenario, ancestors, ready
}
