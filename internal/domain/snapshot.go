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
	PullRequest           PullRequest
	Participants          []Participant
	Approvals             []Approval
	HeadPushedAt          time.Time
	RequireApprovalOnHead bool
	OpenTasks             int
	Pipeline              *Pipeline
	ChangedPaths          []string
	LastMergeFailure      *MergeFailure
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
