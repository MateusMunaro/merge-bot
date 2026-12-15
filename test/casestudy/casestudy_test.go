package casestudy_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/makershub/mergebot/internal/app"
	"github.com/makershub/mergebot/internal/domain"
	"github.com/makershub/mergebot/internal/domain/rules"
	"github.com/makershub/mergebot/internal/fakebitbucket"
)

type expectation struct {
	merged     []int64
	retargeted []int64
	gates      []int64
	conflicts  []int64
	deleted    []string
	comments   map[int64]string
	results    map[domain.PRID][]app.Result
}

var expectations = map[string]expectation{
	"01-pr-pronto": {
		merged:   []int64{1},
		comments: map[int64]string{1: "Merge feito"},
	},
	"02-caminho-sensivel": {
		comments: map[int64]string{2: "Retido"},
	},
	"03-aprovacao-antiga": {
		comments: map[int64]string{3: string(rules.IDApprovalAfterPush)},
	},
	"04-gate-vermelho": {
		comments: map[int64]string{4: `step "lint"`},
	},
	"05-pilha-linear": {
		merged:     []int64{51, 52, 53},
		retargeted: []int64{52, 53},
		gates:      []int64{52, 53},
		deleted:    []string{"stack/a"},
	},
	"06-pilha-para-na-falha": {
		merged:     []int64{61},
		retargeted: []int64{62},
		gates:      []int64{62},
		comments:   map[int64]string{62: "gate vermelho"},
	},
	"07-conflito": {
		conflicts: []int64{7},
		comments:  map[int64]string{7: "conflito"},
	},
	"08-merge-assincrono": {
		merged:  []int64{8},
		results: map[domain.PRID][]app.Result{8: {app.ResultMergePending, app.ResultMerged}},
	},
	"09-autor-unico-revisor": {
		comments: map[int64]string{9: string(rules.IDIndependentReviewer)},
	},
	"10-gate-de-outro-commit": {
		comments: map[int64]string{10: "outro commit"},
	},
	"11-pilha-em-arvore": {
		merged:     []int64{111, 112, 113},
		retargeted: []int64{112, 113},
		gates:      []int64{112, 113},
	},
	"12-pai-mergeado-por-pessoa": {
		merged:     []int64{122},
		retargeted: []int64{122},
		gates:      []int64{122},
		results:    map[domain.PRID][]app.Result{122: {app.ResultRetargeted, app.ResultMerged}},
	},
}

const rounds = 4

func TestEveryScenarioHasAnExpectation(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "scenarios", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(expectations) {
		t.Errorf("%d cenários em disco, %d expectativas registradas", len(files), len(expectations))
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		if _, ok := expectations[name]; !ok {
			t.Errorf("cenário %s sem expectativa registrada", name)
		}
	}
}

func TestScenariosInLiveMode(t *testing.T) {
	for name, want := range expectations {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, name, app.ModeLive)
			b.run(rounds)
			state := b.state()
			assertIDs(t, "merges", writesOf(state, "merge"), want.merged)
			assertIDs(t, "trocas de destino", writesOf(state, "retarget"), want.retargeted)
			assertIDs(t, "gates iniciados pela plataforma", writesOf(state, "auto-gate"), want.gates)
			assertIDs(t, "gates iniciados pelo bot", writesOf(state, "trigger-gate"), nil)
			assertIDs(t, "conflitos", writesOf(state, "merge-conflict"), want.conflicts)
			assertBranches(t, branchesDeleted(state), want.deleted)
			for pr, fragment := range want.comments {
				if body := commentOn(state, pr); !strings.Contains(body, fragment) {
					t.Errorf("comentário do PR #%d deveria conter %q, veio:\n%s", pr, fragment, body)
				}
			}
			for pr, results := range want.results {
				if got := b.results(pr); !slices.Equal(got, results) {
					t.Errorf("resultados do PR #%d: esperava %v, veio %v", pr, results, got)
				}
			}
			assertSafetyInvariants(t, state)
		})
	}
}

func TestShadowModeNeverWrites(t *testing.T) {
	for name := range expectations {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, name, app.ModeShadow)
			b.run(rounds)
			state := b.state()
			if len(state.Writes) > 0 {
				t.Fatalf("modo sombra escreveu no Bitbucket: %+v", state.Writes)
			}
		})
	}
}

func TestShadowModeSaysWhatItWouldDo(t *testing.T) {
	b := newBench(t, "01-pr-pronto", app.ModeShadow)
	b.run(rounds)
	if body := commentOn(b.state(), 1); !strings.Contains(body, "Eu faria o merge") {
		t.Fatalf("comentário do modo sombra inesperado:\n%s", body)
	}
}

func TestOffModeStaysSilent(t *testing.T) {
	b := newBench(t, "01-pr-pronto", app.ModeOff)
	b.run(rounds)
	state := b.state()
	if len(state.Writes) > 0 || len(state.Comments) > 0 {
		t.Fatalf("modo desligado não pode escrever nem comentar: %+v %+v", state.Writes, state.Comments)
	}
	if len(b.decisions.Records()) == 0 {
		t.Fatal("modo desligado ainda deve registrar as decisões")
	}
}

func TestCommentIsEditedInsteadOfDuplicated(t *testing.T) {
	b := newBench(t, "05-pilha-linear", app.ModeLive)
	b.run(rounds)
	perPR := map[int64]int{}
	for _, c := range b.state().Comments {
		perPR[c.PR]++
	}
	for pr, count := range perPR {
		if count > 1 {
			t.Errorf("PR #%d recebeu %d comentários; o bot mantém um só", pr, count)
		}
	}
}

func TestLeasesAreReleasedAfterEveryScenario(t *testing.T) {
	for name := range expectations {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, name, app.ModeLive)
			b.run(rounds)
			if b.leases.Held(targetBranch) {
				t.Fatal("a trava da dev ficou presa")
			}
		})
	}
}

func assertSafetyInvariants(t *testing.T, state fakebitbucket.State) {
	t.Helper()
	sensitive, err := rules.NewNoSensitivePaths(rules.DefaultSensitivePatterns)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range state.Writes {
		if w.Kind != "merge" {
			continue
		}
		if w.Branch != targetBranch {
			t.Errorf("merge do PR #%d em %q, fora da %s", w.PR, w.Branch, targetBranch)
		}
		if !greenGateFor(state, w) {
			t.Errorf("S1 violada: PR #%d mergeado sem gate verde no topo %s contra %q", w.PR, w.Detail, w.Branch)
		}
		pr := findPR(state, w.PR)
		snap := domain.Snapshot{ChangedPaths: pr.ChangedPaths}
		if sensitive.Evaluate(snap).Outcome != domain.OutcomePass {
			t.Errorf("S4 violada: PR #%d mergeado tocando caminho sensível", w.PR)
		}
	}
}

// greenGateFor procura um gate do PR que, na hora do merge, já tinha terminado verde no topo
// mergeado e contra a branch que recebeu o merge.
func greenGateFor(state fakebitbucket.State, merge fakebitbucket.Write) bool {
	for _, p := range state.Scenario.Pipelines {
		if p.PRID == merge.PR && p.Commit == merge.Detail && p.Destination == merge.Branch &&
			p.Result == "SUCCESSFUL" && !p.FinishesOn.After(merge.At) {
			return true
		}
	}
	return false
}

func findPR(state fakebitbucket.State, id int64) fakebitbucket.PR {
	for _, pr := range state.Scenario.PullRequests {
		if pr.ID == id {
			return pr
		}
	}
	return fakebitbucket.PR{}
}

func assertIDs(t *testing.T, label string, got, want []int64) {
	t.Helper()
	if !slices.Equal(got, want) && !(len(got) == 0 && len(want) == 0) {
		t.Errorf("%s: esperava %v, veio %v", label, want, got)
	}
}

func assertBranches(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) && !(len(got) == 0 && len(want) == 0) {
		t.Errorf("branches apagadas: esperava %v, veio %v", want, got)
	}
}
