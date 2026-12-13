package rules

import "github.com/makershub/mergebot/internal/domain"

type NoFailedMergeOnHead struct{}

func (NoFailedMergeOnHead) ID() domain.RuleID { return IDNoFailedMergeOnHead }

func (r NoFailedMergeOnHead) Evaluate(s domain.Snapshot) domain.Verdict {
	failure := s.LastMergeFailure
	if failure != nil && failure.HeadSHA.Matches(s.PullRequest.HeadSHA) {
		return domain.Wait(r.ID(), "o último merge deste topo falhou ("+failure.Reason+"), aguardando um push novo")
	}
	return domain.Pass(r.ID())
}
