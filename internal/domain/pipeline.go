package domain

type PipelineStatus string

const (
	PipelinePending    PipelineStatus = "PENDING"
	PipelineRunning    PipelineStatus = "RUNNING"
	PipelineSuccessful PipelineStatus = "SUCCESSFUL"
	PipelineFailed     PipelineStatus = "FAILED"
	PipelineStopped    PipelineStatus = "STOPPED"
)

type Pipeline struct {
	CommitSHA  SHA
	Status     PipelineStatus
	FailedStep string
}
