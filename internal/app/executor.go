package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/makershub/mergebot/internal/domain"
)

type Executor struct {
	reader   PullRequestReader
	writer   PullRequestWriter
	leases   LeaseManager
	pending  PendingMergeStore
	failures MergeFailureStore
	promoter *Promoter
	policy   domain.Policy
	leaseTTL time.Duration
	clock    Clock
}

type ExecutorDeps struct {
	Reader   PullRequestReader
	Writer   PullRequestWriter
	Leases   LeaseManager
	Pending  PendingMergeStore
	Failures MergeFailureStore
	Promoter *Promoter
	Policy   domain.Policy
	LeaseTTL time.Duration
	Clock    Clock
}

func NewExecutor(d ExecutorDeps) *Executor {
	return &Executor{
		reader:   d.Reader,
		writer:   d.Writer,
		leases:   d.Leases,
		pending:  d.Pending,
		failures: d.Failures,
		promoter: d.Promoter,
		policy:   d.Policy,
		leaseTTL: d.LeaseTTL,
		clock:    d.Clock,
	}
}

func HolderFor(id domain.PRID) string {
	return fmt.Sprintf("pr-%d", id)
}

func (e *Executor) Attempt(ctx context.Context, pr domain.PullRequest) (Attempt, error) {
	lease, acquired, err := e.leases.Acquire(ctx, pr.DestinationBranch, HolderFor(pr.ID), e.leaseTTL)
	if err != nil {
		return Attempt{}, fmt.Errorf("pegar a trava de %q: %w", pr.DestinationBranch, err)
	}
	if !acquired {
		return Attempt{}, ErrRetryLater
	}
	attempt, keepLease, err := e.attemptHolding(ctx, pr.ID, lease)
	if !keepLease {
		err = errors.Join(err, e.leases.Release(context.WithoutCancel(ctx), lease))
	}
	return attempt, err
}

func (e *Executor) attemptHolding(ctx context.Context, id domain.PRID, lease Lease) (Attempt, bool, error) {
	fresh, err := e.reader.Snapshot(ctx, id)
	if err != nil {
		return Attempt{}, false, fmt.Errorf("reler o PR #%d antes do merge: %w", id, err)
	}
	decision := domain.Decide(fresh, e.policy)
	if decision.Action != domain.ActionMerge {
		return Attempt{Decision: decision, Result: ResultStale}, false, nil
	}
	merge, err := e.writer.Merge(ctx, fresh.PullRequest)
	if err != nil {
		return Attempt{Decision: decision}, false, fmt.Errorf("merge do PR #%d: %w", id, err)
	}
	return e.settle(ctx, decision, merge, lease)
}

func (e *Executor) settle(ctx context.Context, decision domain.Decision, merge MergeResult, lease Lease) (Attempt, bool, error) {
	attempt := Attempt{Decision: decision, Detail: merge.Detail}
	switch merge.Outcome {
	case MergeCompleted:
		attempt.Result = ResultMerged
		return attempt, false, e.promoter.Promote(ctx, decision.PullRequest)
	case MergeAccepted:
		attempt.Result = ResultMergePending
		return attempt, true, e.pending.SavePending(ctx, PendingMerge{
			PR:        decision.PullRequest.ID,
			HeadSHA:   decision.PullRequest.HeadSHA,
			Lease:     lease,
			StartedAt: e.clock.Now(),
		})
	case MergeSimulated:
		attempt.Result = ResultSimulated
		return attempt, false, nil
	case MergeConflict:
		attempt.Result = ResultConflict
	default:
		attempt.Result = ResultRejected
	}
	return attempt, false, e.failures.RecordFailure(ctx, decision.PullRequest.ID, domain.MergeFailure{
		HeadSHA: decision.PullRequest.HeadSHA,
		Reason:  failureReason(attempt.Result),
	})
}

func failureReason(result Result) string {
	if result == ResultConflict {
		return "conflito com o destino"
	}
	return "recusado pela plataforma"
}
