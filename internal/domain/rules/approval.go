package rules

import (
	"fmt"
	"strings"

	"github.com/makershub/mergebot/internal/domain"
)

// ApprovalAfterPush demands approvals given to the current head. With Min zero every reviewer
// must approve; with Min above zero it is enough that Min people other than the author did.
// Either way an approval older than the last push does not count.
type ApprovalAfterPush struct {
	Min int
}

func (ApprovalAfterPush) ID() domain.RuleID { return IDApprovalAfterPush }

func (r ApprovalAfterPush) Evaluate(s domain.Snapshot) domain.Verdict {
	if !s.RequireApprovalOnHead && s.HeadPushedAt.IsZero() {
		return domain.Wait(r.ID(), "não foi possível saber quando o topo atual foi enviado")
	}
	if r.Min > 0 {
		return r.evaluateQuorum(s)
	}
	missing := make([]string, 0)
	for _, reviewer := range s.Reviewers() {
		if !reviewer.Approved || !current(s, reviewer.User) {
			missing = append(missing, reviewer.Label())
		}
	}
	if len(missing) > 0 {
		return domain.Wait(r.ID(), "falta aprovação "+moment(s)+" de: "+strings.Join(missing, ", "))
	}
	return domain.Pass(r.ID())
}

func (r ApprovalAfterPush) evaluateQuorum(s domain.Snapshot) domain.Verdict {
	seen := make(map[domain.UserID]bool, len(s.Participants))
	approvers := make([]string, 0, r.Min)
	for _, p := range s.Participants {
		if p.User == s.PullRequest.Author || seen[p.User] || !p.Approved || !current(s, p.User) {
			continue
		}
		seen[p.User] = true
		approvers = append(approvers, p.Label())
	}
	if len(approvers) >= r.Min {
		return domain.Pass(r.ID())
	}
	when := "depois do último push"
	if s.RequireApprovalOnHead {
		when = "no commit atual"
	}
	reason := fmt.Sprintf("%d de %d aprovações %s", len(approvers), r.Min, when)
	if len(approvers) > 0 {
		reason += " (" + strings.Join(approvers, ", ") + ")"
	}
	return domain.Wait(r.ID(), reason)
}

func current(s domain.Snapshot, user domain.UserID) bool {
	if s.RequireApprovalOnHead {
		return s.ApprovedOnHead(user)
	}
	return s.ApprovedAfter(user, s.HeadPushedAt)
}

func moment(s domain.Snapshot) string {
	if s.RequireApprovalOnHead {
		return "no commit atual"
	}
	return "posterior ao último push"
}
