package rules

import (
	"strings"

	"github.com/makershub/mergebot/internal/domain"
)

type NoChangesRequested struct{}

func (NoChangesRequested) ID() domain.RuleID { return IDNoChangesRequested }

func (r NoChangesRequested) Evaluate(s domain.Snapshot) domain.Verdict {
	requesters := make([]string, 0)
	for _, p := range s.Participants {
		if p.ChangesRequested {
			requesters = append(requesters, p.Label())
		}
	}
	if len(requesters) > 0 {
		return domain.Wait(r.ID(), "mudança pedida por: "+strings.Join(requesters, ", "))
	}
	return domain.Pass(r.ID())
}
