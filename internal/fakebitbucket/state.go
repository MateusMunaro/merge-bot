package fakebitbucket

import "time"

const (
	MergeOK       = ""
	MergeConflict = "conflict"
	MergeAccepted = "accepted"
	MergeRejected = "rejected"
)

type Scenario struct {
	Name         string     `json:"name"`
	Description  string     `json:"description"`
	PullRequests []PR       `json:"pullRequests"`
	Pipelines    []Pipeline `json:"pipelines"`
	RerunResult  string     `json:"rerunResult"`
	// GateSeconds é quanto dura um pipeline iniciado depois de o cenário carregar. Zero termina na hora.
	GateSeconds int `json:"gateSeconds,omitempty"`
	// NoAutoGate imita um PR em que o Bitbucket não inicia pipeline na troca de destino, como
	// quando a mensagem do commit do topo tem [skip ci].
	NoAutoGate bool `json:"noAutoGate,omitempty"`
}

type User struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

type Participant struct {
	User     User   `json:"user"`
	Role     string `json:"role"`
	Approved bool   `json:"approved"`
	State    string `json:"state,omitempty"`
}

type Activity struct {
	Kind   string    `json:"kind"`
	Date   time.Time `json:"date"`
	Commit string    `json:"commit,omitempty"`
	// Destination é o destino do PR naquele momento. Vazio quer dizer o destino do cenário.
	Destination string `json:"destination,omitempty"`
	User        User   `json:"user,omitempty"`
}

type PR struct {
	ID                int64         `json:"id"`
	Title             string        `json:"title"`
	State             string        `json:"state"`
	Author            User          `json:"author"`
	Source            string        `json:"source"`
	Destination       string        `json:"destination"`
	Head              string        `json:"head"`
	CloseSourceBranch bool          `json:"closeSourceBranch"`
	Draft             bool          `json:"draft,omitempty"`
	Participants      []Participant `json:"participants"`
	Activity          []Activity    `json:"activity"`
	OpenTasks         int           `json:"openTasks"`
	ChangedPaths      []string      `json:"changedPaths"`
	MergeBehavior     string        `json:"mergeBehavior,omitempty"`
	// Commits são os commits que o PR leva para o destino. Vazio quer dizer só o topo.
	Commits []string `json:"commits,omitempty"`
}

type Pipeline struct {
	UUID    string `json:"uuid"`
	PRID    int64  `json:"prId,omitempty"`
	RefName string `json:"refName,omitempty"`
	// Destination é o destino contra o qual o pipeline do PR rodou. Vazio num cenário quer dizer
	// o destino do PR no momento em que o cenário carrega.
	Destination string `json:"destination,omitempty"`
	// Selector é o nome do pipeline custom, quando ele foi rodado à mão na branch.
	Selector   string    `json:"selector,omitempty"`
	Commit     string    `json:"commit"`
	State      string    `json:"state"`
	Result     string    `json:"result,omitempty"`
	FailedStep string    `json:"failedStep,omitempty"`
	CreatedOn  time.Time `json:"createdOn"`
	FinishesOn time.Time `json:"finishesOn,omitzero"`
}

func (p Pipeline) runningAt(now time.Time) bool {
	return p.State != "COMPLETED" || now.Before(p.FinishesOn)
}

type Write struct {
	Kind   string    `json:"kind"`
	PR     int64     `json:"pr,omitempty"`
	Branch string    `json:"branch,omitempty"`
	Detail string    `json:"detail,omitempty"`
	At     time.Time `json:"at"`
}

type Comment struct {
	ID   int64  `json:"id"`
	PR   int64  `json:"pr"`
	Body string `json:"body"`
}

type State struct {
	Scenario Scenario  `json:"scenario"`
	Writes   []Write   `json:"writes"`
	Comments []Comment `json:"comments"`
}
