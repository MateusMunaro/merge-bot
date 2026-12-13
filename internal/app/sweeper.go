package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

type Sweeper struct {
	reader   PullRequestReader
	pending  PendingMergeStore
	queue    Enqueuer
	interval time.Duration
	trigger  chan struct{}
	logger   *slog.Logger
}

func NewSweeper(reader PullRequestReader, pending PendingMergeStore, queue Enqueuer, interval time.Duration, logger *slog.Logger) *Sweeper {
	return &Sweeper{
		reader:   reader,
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

func (s *Sweeper) Sweep(ctx context.Context) error {
	open, err := s.reader.OpenPullRequests(ctx)
	if err != nil {
		return fmt.Errorf("listar PRs abertos: %w", err)
	}
	for _, pr := range open {
		s.queue.Add(pr.ID)
	}
	pending, err := s.pending.ListPending(ctx)
	if err != nil {
		return fmt.Errorf("listar merges pendentes: %w", err)
	}
	for _, p := range pending {
		s.queue.Add(p.PR)
	}
	s.logger.DebugContext(ctx, "varredura concluída", "open", len(open), "pending", len(pending))
	return nil
}
