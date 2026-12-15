package domain

import "time"

type PRID int64

type UserID string

type PRState string

const (
	PRStateOpen       PRState = "OPEN"
	PRStateMerged     PRState = "MERGED"
	PRStateDeclined   PRState = "DECLINED"
	PRStateSuperseded PRState = "SUPERSEDED"
)

type PullRequest struct {
	ID                PRID    `json:"id"`
	Title             string  `json:"title"`
	State             PRState `json:"state"`
	Author            UserID  `json:"author"`
	SourceBranch      string  `json:"sourceBranch"`
	DestinationBranch string  `json:"destinationBranch"`
	HeadSHA           SHA     `json:"headSha"`
	CloseSourceBranch bool    `json:"closeSourceBranch"`
	Draft             bool    `json:"draft,omitempty"`
	StackExcluded     bool    `json:"-"`
}

func (p PullRequest) IsOpen() bool {
	return p.State == PRStateOpen
}

// Promotable diz se o bot pode trocar o destino do PR quando o pai dele entra.
func (p PullRequest) Promotable() bool {
	return p.IsOpen() && !p.Draft && !p.StackExcluded
}

type ParticipantRole string

const (
	RoleReviewer    ParticipantRole = "REVIEWER"
	RoleParticipant ParticipantRole = "PARTICIPANT"
)

type Participant struct {
	User             UserID
	Name             string
	Role             ParticipantRole
	Approved         bool
	ChangesRequested bool
}

func (p Participant) Label() string {
	if p.Name != "" {
		return p.Name
	}
	return string(p.User)
}

type Approval struct {
	User      UserID
	At        time.Time
	CommitSHA SHA
}
