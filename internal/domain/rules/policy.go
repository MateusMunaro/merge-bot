package rules

import (
	"fmt"

	"github.com/makershub/mergebot/internal/domain"
)

const PolicyVersion = "2026.12.15-1"

var DefaultSensitivePatterns = []string{
	"bitbucket-pipelines.yml",
	"scripts/ci/**",
	"tools/*guard*",
	".husky/**",
}

type Config struct {
	TargetBranch      string
	SensitivePatterns []string
	// MinApprovals is how many people other than the author must approve the current head.
	// Zero demands the approval of every reviewer.
	MinApprovals int
}

func DefaultPolicy(cfg Config) (domain.Policy, error) {
	if cfg.MinApprovals < 0 {
		return domain.Policy{}, fmt.Errorf("mínimo de aprovações inválido: %d", cfg.MinApprovals)
	}
	sensitive, err := NewNoSensitivePaths(cfg.SensitivePatterns)
	if err != nil {
		return domain.Policy{}, err
	}
	version := PolicyVersion
	if cfg.MinApprovals > 0 {
		version = fmt.Sprintf("%s+min-approvals=%d", PolicyVersion, cfg.MinApprovals)
	}
	return domain.Policy{
		Version: version,
		Rules: []domain.Rule{
			OpenToTarget{Branch: cfg.TargetBranch},
			sensitive,
			GateGreenOnHead{},
			IndependentReviewer{},
			ApprovalAfterPush{Min: cfg.MinApprovals},
			NoChangesRequested{},
			NoOpenTasks{},
			NoFailedMergeOnHead{},
			NoOpenDependency{},
		},
	}, nil
}
