package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/makershub/mergebot/internal/domain"
)

type Sweeper struct {
	reader   PullRequestReader
	target   string
	pending  PendingMergeStore
	queue    Enqueuer
	interval time.Duration
	trigger  chan struct{}
	logger   *slog.Logger
}

func NewSweeper(reader PullRequestReader, target string, pending PendingMergeStore, queue Enqueuer, interval time.Duration, logger *slog.Logger) *Sweeper {
	return &Sweeper{
		reader:   reader,
		target:   target,
		pending:  pending,
		queue:    queue,
		interval: interval,
		trigger:  make(chan struct{}, 1),
		logger:   logger,
	}
}

func (s *Sweeper) Trigger() {
	select {
	case s.trigger <- struct{}{}:
	default:
	}
}

func (s *Sweeper) Run(ctx context.Context) error {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		if err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
			s.logger.WarnContext(ctx, "varredura falhou", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		case <-s.trigger:
		}
	}
}

// Sweep põe na fila, do mais antigo ao mais novo, os PRs em que o bot pode fazer algo agora.
func (s *Sweeper) Sweep(ctx context.Context) error {
	open, err := s.reader.OpenPullRequests(ctx)
	if err != nil {
		return fmt.Errorf("listar PRs abertos: %w", err)
	}
	actionable := domain.Actionable(open, s.target)
	for _, pr := range actionable {
		s.queue.Add(pr.ID)
	}
	pending, err := s.pending.ListPending(ctx)
	if err != nil {
		return fmt.Errorf("listar merges pendentes: %w", err)
	}
	for _, p := range pending {
		s.queue.Add(p.PR)
	}
	s.logger.DebugContext(ctx, "varredura concluída", "open", len(open), "actionable", len(actionable), "pending", len(pending))
	return nil
}
