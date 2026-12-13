package domain_test

import (
	"testing"

	"github.com/makershub/mergebot/internal/domain"
)

func open(id domain.PRID, source, destination string) domain.PullRequest {
	return domain.PullRequest{ID: id, State: domain.PRStateOpen, SourceBranch: source, DestinationBranch: destination}
}

func TestPlanRetargetPromotesOnlyDirectChildren(t *testing.T) {
	prs := []domain.PullRequest{
		open(3, "c", "b"),
		open(2, "b", "a"),
		open(4, "d", "a"),
		{ID: 5, State: domain.PRStateDeclined, SourceBranch: "e", DestinationBranch: "a"},
	}
	steps := domain.PlanRetarget("a", "dev", prs)
	want := []struct {
		kind domain.StepKind
		id   domain.PRID
	}{
		{domain.StepRetarget, 2}, {domain.StepTriggerGate, 2},
		{domain.StepRetarget, 4}, {domain.StepTriggerGate, 4},
	}
	if len(steps) != len(want) {
		t.Fatalf("esperava %d passos, veio %d: %+v", len(want), len(steps), steps)
	}
	for i, w := range want {
		if steps[i].Kind != w.kind || steps[i].PullRequest.ID != w.id || steps[i].PullRequest.DestinationBranch != "dev" {
			t.Fatalf("passo %d: esperava %s #%d -> dev, veio %+v", i, w.kind, w.id, steps[i])
		}
	}
}

func TestPlanRetargetIgnoresTargetItself(t *testing.T) {
	if steps := domain.PlanRetarget("dev", "dev", []domain.PullRequest{open(1, "x", "dev")}); len(steps) != 0 {
		t.Fatalf("não há o que promover quando o pai é a própria dev: %+v", steps)
	}
}

func TestSHAMatchesByPrefixOnly(t *testing.T) {
	cases := []struct {
		a, b domain.SHA
		want bool
	}{
		{"abcdef1234567890", "abcdef123456", true},
		{"abcdef123456", "abcdef1234567890", true},
		{"abcdef1", "abcdef2", false},
		{"abc", "abc", false},
		{"ABCDEF12", "abcdef12", true},
	}
	for _, c := range cases {
		if got := c.a.Matches(c.b); got != c.want {
			t.Errorf("%s ~ %s: esperava %v, veio %v", c.a, c.b, c.want, got)
		}
	}
}
