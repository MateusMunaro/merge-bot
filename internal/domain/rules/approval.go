package rules

import (
	"strings"

	"github.com/makershub/mergebot/internal/domain"
)

type ApprovalAfterPush struct{}

func (ApprovalAfterPush) ID() domain.RuleID { return IDApprovalAfterPush }

func (r ApprovalAfterPush) Evaluate(s domain.Snapshot) domain.Verdict {
	if s.RequireApprovalOnHead {
		return r.evaluateOnHead(s)
	}
	if s.HeadPushedAt.IsZero() {
		return domain.Wait(r.ID(), "não foi possível saber quando o topo atual foi enviado")
	}
	missing := make([]string, 0)
	for _, reviewer := range s.Reviewers() {
		if !reviewer.Approved || !s.ApprovedAfter(reviewer.User, s.HeadPushedAt) {
			missing = append(missing, reviewer.Label())
		}
	}
	if len(missing) > 0 {
		return domain.Wait(r.ID(), "falta aprovação posterior ao último push de: "+strings.Join(missing, ", "))
	}
	return domain.Pass(r.ID())
}

func (r ApprovalAfterPush) evaluateOnHead(s domain.Snapshot) domain.Verdict {
	var missing []string
	for _, reviewer := range s.Reviewers() {
		if !reviewer.Approved || !s.ApprovedOnHead(reviewer.User) {
			missing = append(missing, reviewer.Label())
		}
	}
	if len(missing) > 0 {
		return domain.Wait(r.ID(), "falta aprovação no commit atual de: "+strings.Join(missing, ", "))
	}
	return domain.Pass(r.ID())
}
