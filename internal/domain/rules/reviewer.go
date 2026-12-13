package rules

import "github.com/makershub/mergebot/internal/domain"

type IndependentReviewer struct{}

func (IndependentReviewer) ID() domain.RuleID { return IDIndependentReviewer }

func (r IndependentReviewer) Evaluate(s domain.Snapshot) domain.Verdict {
	if len(s.Reviewers()) == 0 {
		return domain.Wait(r.ID(), "o PR precisa de ao menos um revisor além do autor")
	}
	return domain.Pass(r.ID())
}
