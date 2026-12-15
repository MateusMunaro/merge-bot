package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/makershub/mergebot/internal/domain"
)

type PullRequestReader interface {
	Snapshot(ctx context.Context, id domain.PRID) (domain.Snapshot, error)
	OpenPullRequests(ctx context.Context) ([]domain.PullRequest, error)
	MergedPullRequestFrom(ctx context.Context, sourceBranch string) (domain.PullRequest, bool, error)
	// Commits devolve os commits que o PR levaria para o destino.
	Commits(ctx context.Context, id domain.PRID) ([]domain.SHA, error)
}

type MergeOutcome string

const (
	MergeCompleted MergeOutcome = "COMPLETED"
	MergeAccepted  MergeOutcome = "ACCEPTED"
	MergeConflict  MergeOutcome = "CONFLICT"
	MergeRejected  MergeOutcome = "REJECTED"
	MergeSimulated MergeOutcome = "SIMULATED"
)

type MergeResult struct {
	Outcome MergeOutcome
	Detail  string
}

type PullRequestWriter interface {
	Merge(ctx context.Context, pr domain.PullRequest) (MergeResult, error)
	// Retarget troca o destino e garante que um gate novo comece, pela plataforma ou pelo adaptador.
	Retarget(ctx context.Context, pr domain.PullRequest) error
	// TriggerGate inicia o gate de um PR que ficou sem um depois da troca de destino.
	TriggerGate(ctx context.Context, pr domain.PullRequest) error
	DeleteBranch(ctx context.Context, branch string) error
}

type Commenter interface {
	CreateComment(ctx context.Context, id domain.PRID, body string) (int64, error)
	EditComment(ctx context.Context, id domain.PRID, commentID int64, body string) error
}

type Lease struct {
	Branch string
	Holder string
	Token  int64
}

type LeaseManager interface {
	Acquire(ctx context.Context, branch, holder string, ttl time.Duration) (Lease, bool, error)
	Release(ctx context.Context, lease Lease) error
}

type PendingMerge struct {
	PR        domain.PRID
	HeadSHA   domain.SHA
	Lease     Lease
	StartedAt time.Time
}

type PendingMergeStore interface {
	SavePending(ctx context.Context, p PendingMerge) error
	FindPending(ctx context.Context, id domain.PRID) (PendingMerge, bool, error)
	DeletePending(ctx context.Context, id domain.PRID) error
	ListPending(ctx context.Context) ([]PendingMerge, error)
}

type MergeFailureStore interface {
	LastFailure(ctx context.Context, id domain.PRID) (domain.MergeFailure, bool, error)
	RecordFailure(ctx context.Context, id domain.PRID, failure domain.MergeFailure) error
}

type DecisionRecorder interface {
	Record(ctx context.Context, record DecisionRecord) error
}

type StoredComment struct {
	PR        domain.PRID
	CommentID int64
	BodyHash  string
}

type CommentStore interface {
	FindComment(ctx context.Context, id domain.PRID) (StoredComment, bool, error)
	SaveComment(ctx context.Context, c StoredComment) error
}

type Enqueuer interface {
	Add(id domain.PRID)
}

type Event struct {
	ID        int64
	Type      string
	Payload   json.RawMessage
	CreatedAt time.Time
}

type EventSource interface {
	Dispatch(ctx context.Context, limit int, publish func(context.Context, Event) error) (int, error)
}

type Publisher interface {
	Publish(ctx context.Context, e Event) error
}

type Clock interface {
	Now() time.Time
}

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now().UTC() }
