package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/makershub/mergebot/internal/domain"
)

// gateStartGrace é quanto o bot espera a plataforma iniciar o gate depois de uma troca de destino.
// Nas trocas observadas no makershub ela levou segundos.
const gateStartGrace = 3 * time.Minute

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
		return r.hold(ctx, snap, decision)
	}
	attempt, err := r.executor.Attempt(ctx, snap.PullRequest)
	if errors.Is(err, ErrRetryLater) {
		return errors.Join(r.conclude(ctx, Attempt{Decision: decision, Result: ResultQueued}), ErrRetryLater)
	}
	if attempt.Result == "" {
		return err
	}
	// O resultado fica registrado mesmo quando um passo posterior ao merge falha.
	return errors.Join(err, r.conclude(ctx, attempt))
}

// hold registra por que o PR não entra agora. Se o que falta é um gate contra o destino novo e a
// plataforma não o iniciou, o bot inicia um.
func (r *Reconciler) hold(ctx context.Context, snap domain.Snapshot, decision domain.Decision) error {
	attempt := Attempt{Decision: decision, Result: ResultEvaluated}
	since, missing := snap.GateMissingSince()
	if missing && snap.PullRequest.Promotable() && r.clock.Now().Sub(since) >= gateStartGrace {
		started, err := r.promoter.StartGate(ctx, snap.PullRequest)
		if err != nil {
			return err
		}
		if started {
			attempt.Result = ResultGateStarted
		}
	}
	return r.conclude(ctx, attempt)
}

func (r *Reconciler) isStackChild(pr domain.PullRequest) bool {
	return pr.Promotable() && pr.DestinationBranch != r.target
}

// healStack promove o filho cujo pai entrou, pelo bot ou por uma pessoa. O filho vai para onde o
// pai entrou, e não direto para o alvo: se o pai entrou numa branch intermediária, o filho
// continua na pilha e só chega ao alvo quando ela chegar. Sem vaga nas máquinas, ele espera.
func (r *Reconciler) healStack(ctx context.Context, snap domain.Snapshot) error {
	pr := snap.PullRequest
	parent, found, err := r.reader.MergedPullRequestFrom(ctx, pr.DestinationBranch)
	if err != nil {
		return fmt.Errorf("procurar o pai do PR #%d: %w", pr.ID, err)
	}
	decision := domain.Decide(snap, r.policy)
	if !found || parent.State != domain.PRStateMerged || parent.DestinationBranch == "" {
		return r.conclude(ctx, Attempt{Decision: decision, Result: ResultEvaluated})
	}
	attempt := Attempt{Decision: decision, Result: ResultAwaitingRunner, Detail: pr.DestinationBranch, Base: parent.DestinationBranch}
	moved, err := r.promoter.Retarget(ctx, pr, parent)
	if moved {
		attempt.Result = ResultRetargeted
	} else if err != nil {
		return err
	}
	return errors.Join(err, r.conclude(ctx, attempt))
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
		Base:       attempt.Base,
		RecordedAt: r.clock.Now(),
	}
	return errors.Join(
		r.recorder.Record(ctx, record),
		r.reporter.Report(ctx, record),
	)
}
