package bitbucket

import (
	"time"

	"github.com/makershub/mergebot/internal/domain"
)

type userDTO struct {
	UUID        string `json:"uuid"`
	DisplayName string `json:"display_name"`
}

type endpointDTO struct {
	Branch struct {
		Name string `json:"name"`
	} `json:"branch"`
	Commit struct {
		Hash string `json:"hash"`
	} `json:"commit"`
}

type participantDTO struct {
	User     userDTO `json:"user"`
	Role     string  `json:"role"`
	Approved bool    `json:"approved"`
	State    *string `json:"state"`
}

type pullRequestDTO struct {
	ID                int64            `json:"id"`
	Title             string           `json:"title"`
	State             string           `json:"state"`
	Draft             bool             `json:"draft"`
	Author            userDTO          `json:"author"`
	Source            endpointDTO      `json:"source"`
	Destination       endpointDTO      `json:"destination"`
	CloseSourceBranch bool             `json:"close_source_branch"`
	Participants      []participantDTO `json:"participants"`
}

func (p pullRequestDTO) toDomain() domain.PullRequest {
	return domain.PullRequest{
		ID:                domain.PRID(p.ID),
		Title:             p.Title,
		State:             domain.PRState(p.State),
		Author:            domain.UserID(p.Author.UUID),
		SourceBranch:      p.Source.Branch.Name,
		DestinationBranch: p.Destination.Branch.Name,
		HeadSHA:           domain.SHA(p.Source.Commit.Hash),
		CloseSourceBranch: p.CloseSourceBranch,
		Draft:             p.Draft,
	}
}

func (p pullRequestDTO) participants() []domain.Participant {
	const changesRequested = "changes_requested"
	out := make([]domain.Participant, 0, len(p.Participants))
	for _, dto := range p.Participants {
		out = append(out, domain.Participant{
			User:             domain.UserID(dto.User.UUID),
			Name:             dto.User.DisplayName,
			Role:             domain.ParticipantRole(dto.Role),
			Approved:         dto.Approved,
			ChangesRequested: dto.State != nil && *dto.State == changesRequested,
		})
	}
	return out
}

type activityDTO struct {
	Update *struct {
		Date        time.Time   `json:"date"`
		Source      endpointDTO `json:"source"`
		Destination endpointDTO `json:"destination"`
	} `json:"update"`
	Approval *struct {
		Date time.Time `json:"date"`
		User userDTO   `json:"user"`
	} `json:"approval"`
}

type taskDTO struct {
	State string `json:"state"`
}

type diffstatDTO struct {
	Old *struct {
		Path string `json:"path"`
	} `json:"old"`
	New *struct {
		Path string `json:"path"`
	} `json:"new"`
}

type stateDTO struct {
	Name  string `json:"name"`
	Stage *struct {
		Name string `json:"name"`
	} `json:"stage"`
	Result *struct {
		Name string `json:"name"`
	} `json:"result"`
}

// active diz se o pipeline ocupa ou vai ocupar máquina. Pausado à espera de um step manual não ocupa.
func (s stateDTO) active() bool {
	if s.Name == "COMPLETED" {
		return false
	}
	return s.Stage == nil || (s.Stage.Name != "PAUSED" && s.Stage.Name != "HALTED")
}

func (s stateDTO) resultName() string {
	if s.Result == nil {
		return ""
	}
	return s.Result.Name
}

type pipelineDTO struct {
	UUID   string   `json:"uuid"`
	State  stateDTO `json:"state"`
	Target struct {
		Type    string `json:"type"`
		RefName string `json:"ref_name"`
		Commit  struct {
			Hash string `json:"hash"`
		} `json:"commit"`
		Selector struct {
			Type    string `json:"type"`
			Pattern string `json:"pattern"`
		} `json:"selector"`
		Destination string `json:"destination"`
		PullRequest *struct {
			ID int64 `json:"id"`
		} `json:"pullrequest"`
	} `json:"target"`
}

type stepDTO struct {
	Name  string   `json:"name"`
	State stateDTO `json:"state"`
}

type commentDTO struct {
	ID int64 `json:"id"`
}
