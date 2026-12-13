package rules

import (
	"fmt"

	"github.com/makershub/mergebot/internal/domain"
)

type NoOpenTasks struct{}

func (NoOpenTasks) ID() domain.RuleID { return IDNoOpenTasks }

func (r NoOpenTasks) Evaluate(s domain.Snapshot) domain.Verdict {
	if s.OpenTasks > 0 {
		return domain.Wait(r.ID(), fmt.Sprintf("%d task(s) aberta(s)", s.OpenTasks))
	}
	return domain.Pass(r.ID())
}
