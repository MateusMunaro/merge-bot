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
	User   User      `json:"user,omitempty"`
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
	Participants      []Participant `json:"participants"`
	Activity          []Activity    `json:"activity"`
	OpenTasks         int           `json:"openTasks"`
	ChangedPaths      []string      `json:"changedPaths"`
	MergeBehavior     string        `json:"mergeBehavior,omitempty"`
}

type Pipeline struct {
	UUID       string    `json:"uuid"`
	PRID       int64     `json:"prId,omitempty"`
	RefName    string    `json:"refName,omitempty"`
	Commit     string    `json:"commit"`
	State      string    `json:"state"`
	Result     string    `json:"result,omitempty"`
	FailedStep string    `json:"failedStep,omitempty"`
	CreatedOn  time.Time `json:"createdOn"`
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
