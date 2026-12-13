package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/makershub/mergebot/internal/domain"
)

type Reconciler struct {
	reader         PullRequestReader
	executor       *Executor
	promoter       *Promoter
	pending        PendingMergeStore
	leases         LeaseManager
	recorder       DecisionRecorder
	reporter       Reporter
	policy         domain.Policy
	target         string
	mode           Mode
	pendingTimeout time.Duration
	clock          Clock
}

type ReconcilerDeps struct {
	Reader         PullRequestReader
	Executor       *Executor
	Promoter       *Promoter
	Pending        PendingMergeStore
	Leases         LeaseManager
	Recorder       DecisionRecorder
	Reporter       Reporter
	Policy         domain.Policy
	TargetBranch   string
	Mode           Mode
	PendingTimeout time.Duration
	Clock          Clock
}

func NewReconciler(d ReconcilerDeps) *Reconciler {
	return &Reconciler{
		reader:         d.Reader,
		executor:       d.Executor,
		promoter:       d.Promoter,
		pending:        d.Pending,
		leases:         d.Leases,
		recorder:       d.Recorder,
		reporter:       d.Reporter,
		policy:         d.Policy,
		target:         d.TargetBranch,
		mode:           d.Mode,
		pendingTimeout: d.PendingTimeout,
		clock:          d.Clock,
	}
}

func (r *Reconciler) Reconcile(ctx context.Context, id domain.PRID) error {
	snap, err := r.reader.Snapshot(ctx, id)
	if err != nil {
		return fmt.Errorf("ler o PR #%d: %w", id, err)
	}
	pending, found, err := r.pending.FindPending(ctx, id)
	if err != nil {
		return err
	}
	if found {
		return r.resolvePending(ctx, snap, pending)
	}
	if r.isStackChild(snap.PullRequest) {
		return r.healStack(ctx, snap)
	}
	return r.evaluate(ctx, snap)
}

func (r *Reconciler) evaluate(ctx context.Context, snap domain.Snapshot) error {
	decision := domain.Decide(snap, r.policy)
	if decision.Action != domain.ActionMerge {
		return r.conclude(ctx, Attempt{Decision: decision, Result: ResultEvaluated})
	}
	attempt, err := r.executor.Attempt(ctx, snap.PullRequest)
	if errors.Is(err, ErrRetryLater) {
		return errors.Join(r.conclude(ctx, Attempt{Decision: decision, Result: ResultQueued}), ErrRetryLater)
	}
	if err != nil {
		return err
	}
	return r.conclude(ctx, attempt)
}

func (r *Reconciler) isStackChild(pr domain.PullRequest) bool {
	return pr.IsOpen() && !pr.Draft && !pr.StackExcluded && pr.DestinationBranch != r.target
}

func (r *Reconciler) healStack(ctx context.Context, snap domain.Snapshot) error {
	pr := snap.PullRequest
	_, parentMerged, err := r.reader.MergedPullRequestFrom(ctx, pr.DestinationBranch)
	if err != nil {
		return fmt.Errorf("procurar o pai do PR #%d: %w", pr.ID, err)
	}
	decision := domain.Decide(snap, r.policy)
	if !parentMerged {
		return r.conclude(ctx, Attempt{Decision: decision, Result: ResultEvaluated})
	}
	if err := r.promoter.Retarget(ctx, pr.DestinationBranch, []domain.PullRequest{pr}); err != nil {
		return err
	}
	return r.conclude(ctx, Attempt{Decision: decision, Result: ResultRetargeted, Detail: pr.DestinationBranch})
}

func (r *Reconciler) resolvePending(ctx context.Context, snap domain.Snapshot, p PendingMerge) error {
	decision := domain.Decide(snap, r.policy)
	switch {
	case snap.PullRequest.State == domain.PRStateMerged:
		promoteErr := r.promoter.Promote(ctx, snap.PullRequest)
		return errors.Join(promoteErr, r.finishPending(ctx, p, Attempt{Decision: decision, Result: ResultMerged}))
	case snap.PullRequest.IsOpen() && r.clock.Now().Sub(p.StartedAt) < r.pendingTimeout:
		return ErrRetryLater
	default:
		attempt := Attempt{Decision: decision, Result: ResultAbandoned, Detail: "a plataforma não confirmou o merge a tempo"}
		return errors.Join(r.finishPending(ctx, p, attempt), ErrRetryLater)
	}
}

func (r *Reconciler) finishPending(ctx context.Context, p PendingMerge, attempt Attempt) error {
	return errors.Join(
		r.pending.DeletePending(ctx, p.PR),
		r.leases.Release(ctx, p.Lease),
		r.conclude(ctx, attempt),
	)
}

func (r *Reconciler) conclude(ctx context.Context, attempt Attempt) error {
	record := DecisionRecord{
		Mode:       r.mode,
		Decision:   attempt.Decision,
		Result:     attempt.Result,
		Detail:     attempt.Detail,
		RecordedAt: r.clock.Now(),
	}
	return errors.Join(
		r.recorder.Record(ctx, record),
		r.reporter.Report(ctx, record),
	)
}
