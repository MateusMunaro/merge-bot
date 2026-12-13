package rules_test

import (
	"fmt"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/makershub/mergebot/internal/domain"
	"github.com/makershub/mergebot/internal/domain/rules"
)

var (
	users     = []domain.UserID{"{ana}", "{bruno}", "{carla}"}
	commits   = []domain.SHA{"aaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbb", "aaaaaaa", "ccc"}
	branches  = []string{"dev", "main", "feat/a"}
	statuses  = []domain.PipelineStatus{domain.PipelinePending, domain.PipelineRunning, domain.PipelineSuccessful, domain.PipelineFailed, domain.PipelineStopped, "UNKNOWN"}
	paths     = []string{"src/a.go", "bitbucket-pipelines.yml", "scripts/ci/x.sh", "tools/guard.py", ".husky/pre-push", "scripts/cicd/y.sh"}
	prStates  = []domain.PRState{domain.PRStateOpen, domain.PRStateMerged, domain.PRStateDeclined}
	roles     = []domain.ParticipantRole{domain.RoleReviewer, domain.RoleParticipant}
	baseClock = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
)

func moment(t *rapid.T, label string) time.Time {
	return baseClock.Add(time.Duration(rapid.IntRange(0, 48).Draw(t, label)) * time.Hour)
}

func snapshotGenerator() *rapid.Generator[domain.Snapshot] {
	return rapid.Custom(func(t *rapid.T) domain.Snapshot {
		snap := domain.Snapshot{
			PullRequest: domain.PullRequest{
				ID:                1,
				State:             rapid.SampledFrom(prStates).Draw(t, "state"),
				Author:            rapid.SampledFrom(users).Draw(t, "author"),
				DestinationBranch: rapid.SampledFrom(branches).Draw(t, "destination"),
				HeadSHA:           rapid.SampledFrom(commits).Draw(t, "head"),
			},
			OpenTasks:    rapid.IntRange(0, 2).Draw(t, "tasks"),
			ChangedPaths: rapid.SliceOfN(rapid.SampledFrom(paths), 0, 3).Draw(t, "paths"),
		}
		if rapid.Bool().Draw(t, "pushKnown") {
			snap.HeadPushedAt = moment(t, "pushedAt")
		}
		if rapid.Bool().Draw(t, "hasPipeline") {
			snap.Pipeline = &domain.Pipeline{
				CommitSHA: rapid.SampledFrom(commits).Draw(t, "pipelineCommit"),
				Status:    rapid.SampledFrom(statuses).Draw(t, "pipelineStatus"),
			}
		}
		for i := range rapid.IntRange(0, 3).Draw(t, "participants") {
			snap.Participants = append(snap.Participants, domain.Participant{
				User:             rapid.SampledFrom(users).Draw(t, fmt.Sprintf("user%d", i)),
				Role:             rapid.SampledFrom(roles).Draw(t, fmt.Sprintf("role%d", i)),
				Approved:         rapid.Bool().Draw(t, fmt.Sprintf("approved%d", i)),
				ChangesRequested: rapid.Bool().Draw(t, fmt.Sprintf("changes%d", i)),
			})
		}
		if rapid.Bool().Draw(t, "hasFailure") {
			snap.LastMergeFailure = &domain.MergeFailure{HeadSHA: rapid.SampledFrom(commits).Draw(t, "failedHead"), Reason: "conflito"}
		}
		for i := range rapid.IntRange(0, 4).Draw(t, "approvals") {
			snap.Approvals = append(snap.Approvals, domain.Approval{
				User: rapid.SampledFrom(users).Draw(t, fmt.Sprintf("approver%d", i)),
				At:   moment(t, fmt.Sprintf("approvedAt%d", i)),
			})
		}
		return snap
	})
}

func TestInvariantsHoldForEveryMergeDecision(t *testing.T) {
	policy, err := rules.DefaultPolicy(rules.Config{TargetBranch: "dev", SensitivePatterns: rules.DefaultSensitivePatterns})
	if err != nil {
		t.Fatal(err)
	}
	sensitive, _ := rules.NewNoSensitivePaths(rules.DefaultSensitivePatterns)
	rapid.Check(t, func(t *rapid.T) {
		snap := snapshotGenerator().Draw(t, "snapshot")
		decision := domain.Decide(snap, policy)
		if decision.Action != domain.ActionMerge {
			return
		}
		pr := snap.PullRequest
		if !pr.IsOpen() || pr.DestinationBranch != "dev" {
			t.Fatalf("merge fora do escopo: %+v", pr)
		}
		if snap.Pipeline == nil || snap.Pipeline.Status != domain.PipelineSuccessful || !snap.Pipeline.CommitSHA.Matches(pr.HeadSHA) {
			t.Fatalf("S1 violada: merge sem gate verde no topo: %+v", snap.Pipeline)
		}
		if sensitive.Evaluate(snap).Outcome != domain.OutcomePass {
			t.Fatalf("S4 violada: merge tocando caminho sensível: %v", snap.ChangedPaths)
		}
		reviewers := snap.Reviewers()
		if len(reviewers) == 0 {
			t.Fatal("merge sem revisor independente")
		}
		for _, r := range reviewers {
			if !r.Approved || !snap.ApprovedAfter(r.User, snap.HeadPushedAt) || snap.HeadPushedAt.IsZero() {
				t.Fatalf("merge sem aprovação posterior ao push de %s", r.User)
			}
		}
		for _, p := range snap.Participants {
			if p.ChangesRequested {
				t.Fatalf("merge com mudança pedida por %s", p.User)
			}
		}
		if snap.OpenTasks > 0 {
			t.Fatal("merge com task aberta")
		}
		if f := snap.LastMergeFailure; f != nil && f.HeadSHA.Matches(pr.HeadSHA) {
			t.Fatal("nova tentativa de merge num topo que já falhou")
		}
	})
}

func TestDecisionIsDeterministic(t *testing.T) {
	policy, _ := rules.DefaultPolicy(rules.Config{TargetBranch: "dev", SensitivePatterns: rules.DefaultSensitivePatterns})
	rapid.Check(t, func(t *rapid.T) {
		snap := snapshotGenerator().Draw(t, "snapshot")
		first, second := domain.Decide(snap, policy), domain.Decide(snap, policy)
		if fmt.Sprint(first) != fmt.Sprint(second) {
			t.Fatalf("mesma entrada, decisões diferentes:\n%v\n%v", first, second)
		}
	})
}
