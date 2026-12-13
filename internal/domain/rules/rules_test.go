package rules_test

import (
	"testing"
	"time"

	"github.com/makershub/mergebot/internal/domain"
	"github.com/makershub/mergebot/internal/domain/rules"
)

const (
	head   domain.SHA    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	author domain.UserID = "{ana}"
	review domain.UserID = "{bruno}"
)

var pushedAt = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func readySnapshot() domain.Snapshot {
	return domain.Snapshot{
		PullRequest: domain.PullRequest{
			ID: 1, State: domain.PRStateOpen, Author: author,
			SourceBranch: "feat/x", DestinationBranch: "dev", HeadSHA: head,
		},
		Participants: []domain.Participant{{User: review, Name: "Bruno", Role: domain.RoleReviewer, Approved: true}},
		Approvals:    []domain.Approval{{User: review, At: pushedAt.Add(time.Hour)}},
		HeadPushedAt: pushedAt,
		Pipeline:     &domain.Pipeline{CommitSHA: head, Status: domain.PipelineSuccessful},
		ChangedPaths: []string{"src/app/service.go"},
	}
}

func defaultPolicy(t *testing.T) domain.Policy {
	t.Helper()
	policy, err := rules.DefaultPolicy(rules.Config{TargetBranch: "dev", SensitivePatterns: rules.DefaultSensitivePatterns})
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func TestReadySnapshotMerges(t *testing.T) {
	decision := domain.Decide(readySnapshot(), defaultPolicy(t))
	if decision.Action != domain.ActionMerge {
		t.Fatalf("esperava merge, veio %s: %+v", decision.State, decision.Blocking())
	}
}

func TestEachRuleBlocksItsCase(t *testing.T) {
	cases := []struct {
		name    string
		rule    domain.RuleID
		outcome domain.Outcome
		mutate  func(*domain.Snapshot)
	}{
		{"PR fechado", rules.IDOpenToTarget, domain.OutcomeIgnore, func(s *domain.Snapshot) { s.PullRequest.State = domain.PRStateMerged }},
		{"destino fora da dev", rules.IDOpenToTarget, domain.OutcomeIgnore, func(s *domain.Snapshot) { s.PullRequest.DestinationBranch = "main" }},
		{"sem gate", rules.IDGateGreenOnHead, domain.OutcomeWait, func(s *domain.Snapshot) { s.Pipeline = nil }},
		{"gate de outro commit", rules.IDGateGreenOnHead, domain.OutcomeWait, func(s *domain.Snapshot) { s.Pipeline.CommitSHA = "bbbbbbbbbbbb" }},
		{"gate vermelho", rules.IDGateGreenOnHead, domain.OutcomeWait, func(s *domain.Snapshot) { s.Pipeline.Status = domain.PipelineFailed }},
		{"gate rodando", rules.IDGateGreenOnHead, domain.OutcomeWait, func(s *domain.Snapshot) { s.Pipeline.Status = domain.PipelineRunning }},
		{"só o autor revisa", rules.IDIndependentReviewer, domain.OutcomeWait, func(s *domain.Snapshot) { s.Participants[0].User = author }},
		{"aprovação antes do push", rules.IDApprovalAfterPush, domain.OutcomeWait, func(s *domain.Snapshot) { s.Approvals[0].At = pushedAt.Add(-time.Minute) }},
		{"aprovação retirada", rules.IDApprovalAfterPush, domain.OutcomeWait, func(s *domain.Snapshot) { s.Participants[0].Approved = false }},
		{"push desconhecido", rules.IDApprovalAfterPush, domain.OutcomeWait, func(s *domain.Snapshot) { s.HeadPushedAt = time.Time{} }},
		{"mudança pedida", rules.IDNoChangesRequested, domain.OutcomeWait, func(s *domain.Snapshot) { s.Participants[0].ChangesRequested = true }},
		{"task aberta", rules.IDNoOpenTasks, domain.OutcomeWait, func(s *domain.Snapshot) { s.OpenTasks = 2 }},
		{"pipeline yml", rules.IDNoSensitivePaths, domain.OutcomeHold, func(s *domain.Snapshot) { s.ChangedPaths = []string{"bitbucket-pipelines.yml"} }},
		{"scripts de CI", rules.IDNoSensitivePaths, domain.OutcomeHold, func(s *domain.Snapshot) { s.ChangedPaths = []string{"scripts/ci/a/b.sh"} }},
		{"guard", rules.IDNoSensitivePaths, domain.OutcomeHold, func(s *domain.Snapshot) { s.ChangedPaths = []string{"tools/pr_guard.py"} }},
		{"merge deste topo já falhou", rules.IDNoFailedMergeOnHead, domain.OutcomeWait, func(s *domain.Snapshot) {
			s.LastMergeFailure = &domain.MergeFailure{HeadSHA: head, Reason: "conflito"}
		}},
		{"husky", rules.IDNoSensitivePaths, domain.OutcomeHold, func(s *domain.Snapshot) { s.ChangedPaths = []string{".husky/pre-commit"} }},
	}
	policy := defaultPolicy(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := readySnapshot()
			tc.mutate(&snap)
			decision := domain.Decide(snap, policy)
			if decision.Action == domain.ActionMerge {
				t.Fatal("não deveria mergear")
			}
			if !hasVerdict(decision, tc.rule, tc.outcome) {
				t.Fatalf("esperava %s=%s, veio %+v", tc.rule, tc.outcome, decision.Blocking())
			}
		})
	}
}

func TestSensitivePrefixDoesNotMatchSiblings(t *testing.T) {
	snap := readySnapshot()
	snap.ChangedPaths = []string{"scripts/cicd/run.sh", "docs/tools/guard.md"}
	if decision := domain.Decide(snap, defaultPolicy(t)); decision.Action != domain.ActionMerge {
		t.Fatalf("caminhos vizinhos não são sensíveis: %+v", decision.Blocking())
	}
}

func TestInvalidSensitivePatternIsRejected(t *testing.T) {
	if _, err := rules.NewNoSensitivePaths([]string{"scripts/[ci"}); err == nil {
		t.Fatal("padrão inválido deveria falhar na construção")
	}
}

func TestEmptyPolicyHolds(t *testing.T) {
	decision := domain.Decide(readySnapshot(), domain.Policy{Version: "vazia"})
	if decision.State != domain.StateHeld {
		t.Fatalf("política vazia deveria reter, veio %s", decision.State)
	}
}

func hasVerdict(d domain.Decision, rule domain.RuleID, outcome domain.Outcome) bool {
	for _, v := range d.Verdicts {
		if v.Rule == rule && v.Outcome == outcome {
			return true
		}
	}
	return false
}
