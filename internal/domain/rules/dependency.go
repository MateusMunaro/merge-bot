package rules

import (
	"fmt"
	"strings"

	"github.com/makershub/mergebot/internal/domain"
)

// NoOpenDependency segura o PR que leva junto commits de outro PR ainda aberto.
type NoOpenDependency struct{}

func (NoOpenDependency) ID() domain.RuleID { return IDNoOpenDependency }

func (r NoOpenDependency) Evaluate(s domain.Snapshot) domain.Verdict {
	if len(s.Carries) == 0 {
		return domain.Pass(r.ID())
	}
	carried := make([]string, 0, len(s.Carries))
	for _, id := range s.Carries {
		carried = append(carried, fmt.Sprintf("#%d", id))
	}
	return domain.Wait(r.ID(), fmt.Sprintf("este PR contém commits de PR ainda aberto (%s), que precisa entrar ou ser fechado antes", strings.Join(carried, ", ")))
}
