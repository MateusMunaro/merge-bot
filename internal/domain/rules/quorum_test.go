package rules_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/makershub/mergebot/internal/domain"
	"github.com/makershub/mergebot/internal/domain/rules"
)

func quorumPolicy(t *testing.T, min int) domain.Policy {
	t.Helper()
	policy, err := rules.DefaultPolicy(rules.Config{
		TargetBranch: "dev", SensitivePatterns: rules.DefaultSensitivePatterns, MinApprovals: min,
	})
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

// panel returns a ready snapshot with five reviewers, none of whom has approved yet.
func panel() domain.Snapshot {
	snap := readySnapshot()
	snap.Participants, snap.Approvals = nil, nil
	for i := range 5 {
		snap.Participants = append(snap.Participants, domain.Participant{
			User: domain.UserID(fmt.Sprintf("{r%d}", i)), Name: fmt.Sprintf("R%d", i), Role: domain.RoleReviewer,
		})
	}
	return snap
}

func approve(s *domain.Snapshot, i int, at time.Time) {
	s.Participants[i].Approved = true
	s.Approvals = append(s.Approvals, domain.Approval{User: s.Participants[i].User, At: at, CommitSHA: head})
}

func approvalVerdict(t *testing.T, d domain.Decision) domain.Verdict {
	t.Helper()
	for _, v := range d.Verdicts {
		if v.Rule == rules.IDApprovalAfterPush {
			return v
		}
	}
	t.Fatal("sem veredito de aprovação")
	return domain.Verdict{}
}

func TestThreeOfFiveApprovalsMerge(t *testing.T) {
	snap := panel()
	for i := range 3 {
		approve(&snap, i, pushedAt.Add(time.Hour))
	}
	if d := domain.Decide(snap, quorumPolicy(t, 3)); d.Action != domain.ActionMerge {
		t.Fatalf("3 de 5 deveria bastar com mínimo 3: %+v", d.Blocking())
	}
	if d := domain.Decide(snap, quorumPolicy(t, 0)); d.Action == domain.ActionMerge {
		t.Fatal("sem mínimo, todo revisor precisa aprovar")
	}
}

func TestStaleAndAuthorApprovalsDoNotCount(t *testing.T) {
	snap := panel()
	approve(&snap, 0, pushedAt.Add(time.Hour))
	approve(&snap, 1, pushedAt.Add(time.Hour))
	approve(&snap, 2, pushedAt.Add(-time.Hour))
	snap.Participants = append(snap.Participants, domain.Participant{User: author, Name: "Ana", Role: domain.RoleParticipant, Approved: true})
	snap.Approvals = append(snap.Approvals, domain.Approval{User: author, At: pushedAt.Add(time.Hour)})
	snap.Participants = append(snap.Participants, snap.Participants[0])

	d := domain.Decide(snap, quorumPolicy(t, 3))
	if d.Action == domain.ActionMerge {
		t.Fatal("aprovação antiga, do autor ou repetida não pode completar o mínimo")
	}
	v := approvalVerdict(t, d)
	if v.Outcome != domain.OutcomeWait || !strings.HasPrefix(v.Reason, "2 de 3 aprovações depois do último push") {
		t.Fatalf("motivo inesperado: %s=%q", v.Outcome, v.Reason)
	}
}

func TestApprovalFromNonReviewerCounts(t *testing.T) {
	snap := panel()
	approve(&snap, 0, pushedAt.Add(time.Hour))
	approve(&snap, 1, pushedAt.Add(time.Hour))
	snap.Participants[2].Role = domain.RoleParticipant
	approve(&snap, 2, pushedAt.Add(time.Hour))
	if d := domain.Decide(snap, quorumPolicy(t, 3)); d.Action != domain.ActionMerge {
		t.Fatalf("aprovação de participante conta, como no Bitbucket: %+v", d.Blocking())
	}
}

func TestQuorumOnHeadIgnoresApprovalOfOldCommit(t *testing.T) {
	snap := panel()
	snap.RequireApprovalOnHead, snap.HeadPushedAt = true, time.Time{}
	for i := range 3 {
		approve(&snap, i, pushedAt)
	}
	if d := domain.Decide(snap, quorumPolicy(t, 3)); d.Action != domain.ActionMerge {
		t.Fatalf("3 aprovações no topo deveriam bastar: %+v", d.Blocking())
	}
	snap.Approvals[2].CommitSHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	v := approvalVerdict(t, domain.Decide(snap, quorumPolicy(t, 3)))
	if v.Outcome != domain.OutcomeWait || !strings.HasPrefix(v.Reason, "2 de 3 aprovações no commit atual") {
		t.Fatalf("motivo inesperado: %s=%q", v.Outcome, v.Reason)
	}
}

func TestQuorumStillStopsOnChangesRequested(t *testing.T) {
	snap := panel()
	for i := range 3 {
		approve(&snap, i, pushedAt.Add(time.Hour))
	}
	snap.Participants[4].ChangesRequested = true
	d := domain.Decide(snap, quorumPolicy(t, 3))
	if d.Action == domain.ActionMerge || !hasVerdict(d, rules.IDNoChangesRequested, domain.OutcomeWait) {
		t.Fatalf("mudança pedida continua bloqueando: %+v", d.Blocking())
	}
}

func TestQuorumWaitsWhenPushTimeIsUnknown(t *testing.T) {
	snap := panel()
	for i := range 3 {
		approve(&snap, i, pushedAt.Add(time.Hour))
	}
	snap.HeadPushedAt = time.Time{}
	if d := domain.Decide(snap, quorumPolicy(t, 3)); d.Action == domain.ActionMerge {
		t.Fatal("sem saber quando foi o push, nenhuma aprovação é comprovadamente posterior")
	}
}

func TestMinApprovalsNamesThePolicy(t *testing.T) {
	if v := quorumPolicy(t, 0).Version; v != rules.PolicyVersion {
		t.Fatalf("sem mínimo a versão não muda: %q", v)
	}
	if v := quorumPolicy(t, 3).Version; v != rules.PolicyVersion+"+min-approvals=3" {
		t.Fatalf("versão deveria registrar o mínimo: %q", v)
	}
	if _, err := rules.DefaultPolicy(rules.Config{TargetBranch: "dev", MinApprovals: -1}); err == nil {
		t.Fatal("mínimo negativo deveria ser recusado")
	}
}
