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
	CommitSHA SHA
	// DestinationBranch é o destino contra o qual o gate rodou. Vazio quer dizer que a plataforma
	// não informa, e aí vale a garantia do adaptador.
	DestinationBranch string
	Status            PipelineStatus
	FailedStep        string
}

// RanAgainst diz se o gate rodou contra o destino dado.
func (p Pipeline) RanAgainst(destination string) bool {
	return p.DestinationBranch == "" || p.DestinationBranch == destination
}
