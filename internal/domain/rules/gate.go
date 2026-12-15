package rules

import (
	"fmt"

	"github.com/makershub/mergebot/internal/domain"
)

type GateGreenOnHead struct{}

func (GateGreenOnHead) ID() domain.RuleID { return IDGateGreenOnHead }

func (r GateGreenOnHead) Evaluate(s domain.Snapshot) domain.Verdict {
	p := s.Pipeline
	switch {
	case p == nil:
		return domain.Wait(r.ID(), "nenhum gate encontrado para o topo do PR")
	case !p.CommitSHA.Matches(s.PullRequest.HeadSHA):
		return domain.Wait(r.ID(), "o gate encontrado é de outro commit")
	case !p.RanAgainst(s.PullRequest.DestinationBranch):
		return domain.Wait(r.ID(), fmt.Sprintf("o último gate rodou contra `%s`, falta um contra `%s`", p.DestinationBranch, s.PullRequest.DestinationBranch))
	case p.Status == domain.PipelineSuccessful:
		return domain.Pass(r.ID())
	case p.Status == domain.PipelineFailed, p.Status == domain.PipelineStopped:
		return domain.Wait(r.ID(), failureReason(*p))
	default:
		return domain.Wait(r.ID(), "gate em andamento")
	}
}

func failureReason(p domain.Pipeline) string {
	if p.FailedStep == "" {
		return "gate vermelho, aguardando um push novo"
	}
	return fmt.Sprintf("gate vermelho no step %q, aguardando um push novo", p.FailedStep)
}
