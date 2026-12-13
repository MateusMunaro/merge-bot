package rules

import (
	"fmt"

	"github.com/makershub/mergebot/internal/domain"
)

type OpenToTarget struct {
	Branch string
}

func (OpenToTarget) ID() domain.RuleID { return IDOpenToTarget }

func (r OpenToTarget) Evaluate(s domain.Snapshot) domain.Verdict {
	pr := s.PullRequest
	if !pr.IsOpen() {
		return domain.Ignore(r.ID(), fmt.Sprintf("o PR está %s", pr.State))
	}
	if pr.DestinationBranch != r.Branch {
		return domain.Ignore(r.ID(), fmt.Sprintf("o destino é %q, não %q", pr.DestinationBranch, r.Branch))
	}
	if pr.Draft {
		return domain.Wait(r.ID(), "o PR está em rascunho")
	}
	return domain.Pass(r.ID())
}
