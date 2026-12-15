package domain

import (
	"strings"
	"time"
)

type MergeFailure struct {
	HeadSHA SHA
	Reason  string
}

type Snapshot struct {
	PullRequest  PullRequest
	Participants []Participant
	Approvals    []Approval
	HeadPushedAt time.Time
	// DestinationChangedAt é quando o PR passou a apontar para o destino atual. Zero quer dizer
	// que ele nunca mudou de destino, ou que a plataforma não informa.
	DestinationChangedAt  time.Time
	RequireApprovalOnHead bool
	OpenTasks             int
	Pipeline              *Pipeline
	ChangedPaths          []string
	LastMergeFailure      *MergeFailure
	// Carries são os PRs abertos cujos commits este PR levaria junto. Só é preenchido logo antes
	// do merge, porque custa leituras a mais.
	Carries []PRID
}

// GateMissingSince diz desde quando falta um gate contra o destino atual num PR que mudou de
// destino: o topo já foi testado, mas contra o destino antigo.
func (s Snapshot) GateMissingSince() (time.Time, bool) {
	p := s.Pipeline
	missing := p != nil && p.CommitSHA.Matches(s.PullRequest.HeadSHA) && !p.RanAgainst(s.PullRequest.DestinationBranch)
	return s.DestinationChangedAt, missing && !s.DestinationChangedAt.IsZero()
}

func (s Snapshot) Reviewers() []Participant {
	reviewers := make([]Participant, 0, len(s.Participants))
	for _, p := range s.Participants {
		if p.Role == RoleReviewer && p.User != s.PullRequest.Author {
			reviewers = append(reviewers, p)
		}
	}
	return reviewers
}

func (s Snapshot) ApprovedAfter(user UserID, moment time.Time) bool {
	for _, a := range s.Approvals {
		if a.User == user && a.At.After(moment) {
			return true
		}
	}
	return false
}

func (s Snapshot) ApprovedOnHead(user UserID) bool {
	head := string(s.PullRequest.HeadSHA)
	for _, a := range s.Approvals {
		if a.User == user && head != "" && strings.EqualFold(string(a.CommitSHA), head) {
			return true
		}
	}
	return false
}
