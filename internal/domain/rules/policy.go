package rules

import "github.com/makershub/mergebot/internal/domain"

const PolicyVersion = "2026.12.06-2"

var DefaultSensitivePatterns = []string{
	"bitbucket-pipelines.yml",
	"scripts/ci/**",
	"tools/*guard*",
	".husky/**",
}

type Config struct {
	TargetBranch      string
	SensitivePatterns []string
}

func DefaultPolicy(cfg Config) (domain.Policy, error) {
	sensitive, err := NewNoSensitivePaths(cfg.SensitivePatterns)
	if err != nil {
		return domain.Policy{}, err
	}
	return domain.Policy{
		Version: PolicyVersion,
		Rules: []domain.Rule{
			OpenToTarget{Branch: cfg.TargetBranch},
			sensitive,
			GateGreenOnHead{},
			IndependentReviewer{},
			ApprovalAfterPush{},
			NoChangesRequested{},
			NoOpenTasks{},
			NoFailedMergeOnHead{},
		},
	}, nil
}
