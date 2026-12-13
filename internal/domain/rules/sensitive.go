package rules

import (
	"fmt"
	"path"
	"strings"

	"github.com/makershub/mergebot/internal/domain"
)

type NoSensitivePaths struct {
	patterns []string
}

func NewNoSensitivePaths(patterns []string) (NoSensitivePaths, error) {
	for _, pattern := range patterns {
		if _, err := path.Match(globPart(pattern), ""); err != nil {
			return NoSensitivePaths{}, fmt.Errorf("padrão de caminho sensível inválido %q: %w", pattern, err)
		}
	}
	return NoSensitivePaths{patterns: append([]string(nil), patterns...)}, nil
}

func (NoSensitivePaths) ID() domain.RuleID { return IDNoSensitivePaths }

func (r NoSensitivePaths) Evaluate(s domain.Snapshot) domain.Verdict {
	touched := make([]string, 0)
	for _, changed := range s.ChangedPaths {
		if r.matchesAny(changed) {
			touched = append(touched, changed)
		}
	}
	if len(touched) > 0 {
		return domain.Hold(r.ID(), "toca caminho sensível ("+strings.Join(touched, ", ")+"): o merge fica com uma pessoa com permissão")
	}
	return domain.Pass(r.ID())
}

func (r NoSensitivePaths) matchesAny(changed string) bool {
	for _, pattern := range r.patterns {
		if matches(pattern, changed) {
			return true
		}
	}
	return false
}

func matches(pattern, changed string) bool {
	if prefix, recursive := strings.CutSuffix(pattern, "/**"); recursive {
		return changed == prefix || strings.HasPrefix(changed, prefix+"/")
	}
	ok, err := path.Match(pattern, changed)
	return err == nil && ok
}

func globPart(pattern string) string {
	if prefix, recursive := strings.CutSuffix(pattern, "/**"); recursive {
		return prefix
	}
	return pattern
}
