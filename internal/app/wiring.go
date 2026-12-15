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
	// Load é opcional: sem ele, MaxActivePipelines não tem efeito.
	Load  LoadReader
	Queue Enqueuer
	Clock Clock
}

type Settings struct {
	Mode           Mode
	Policy         domain.Policy
	TargetBranch   string
	LeaseTTL       time.Duration
	PendingTimeout time.Duration
	// MaxActivePipelines é o número de pipelines ativos no repositório a partir do qual o bot para
	// de iniciar gates. Zero não limita.
	MaxActivePipelines int
}

func Assemble(c Components, s Settings, logger *slog.Logger) *Reconciler {
	reader := WithMergeHistory(c.Reader, c.Failures)
	writer := WriterFor(s.Mode, c.Writer, logger)
	promoter := NewPromoter(reader, writer, NewGateValve(c.Load, c.Leases, s.MaxActivePipelines), c.Queue)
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
