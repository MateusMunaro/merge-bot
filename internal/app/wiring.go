package app

import (
	"log/slog"
	"time"

	"github.com/makershub/mergebot/internal/domain"
)

type Components struct {
	Reader    PullRequestReader
	Writer    PullRequestWriter
	Commenter Commenter
	Leases    LeaseManager
	Pending   PendingMergeStore
	Failures  MergeFailureStore
	Recorder  DecisionRecorder
	Comments  CommentStore
	Queue     Enqueuer
	Clock     Clock
}

type Settings struct {
	Mode           Mode
	Policy         domain.Policy
	TargetBranch   string
	LeaseTTL       time.Duration
	PendingTimeout time.Duration
}

func Assemble(c Components, s Settings, logger *slog.Logger) *Reconciler {
	reader := WithMergeHistory(c.Reader, c.Failures)
	writer := WriterFor(s.Mode, c.Writer, logger)
	promoter := NewPromoter(reader, writer, c.Queue, s.TargetBranch)
	executor := NewExecutor(ExecutorDeps{
		Reader:   reader,
		Writer:   writer,
		Leases:   c.Leases,
		Pending:  c.Pending,
		Failures: c.Failures,
		Promoter: promoter,
		Policy:   s.Policy,
		LeaseTTL: s.LeaseTTL,
		Clock:    c.Clock,
	})
	comments := NewCommentReporter(c.Commenter, c.Comments, MarkdownRenderer{TargetBranch: s.TargetBranch})
	return NewReconciler(ReconcilerDeps{
		Reader:         reader,
		Executor:       executor,
		Promoter:       promoter,
		Pending:        c.Pending,
		Leases:         c.Leases,
		Recorder:       c.Recorder,
		Reporter:       ReporterFor(s.Mode, comments),
		Policy:         s.Policy,
		TargetBranch:   s.TargetBranch,
		Mode:           s.Mode,
		PendingTimeout: s.PendingTimeout,
		Clock:          c.Clock,
	})
}
