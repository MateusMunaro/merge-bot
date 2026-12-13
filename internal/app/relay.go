package app

import (
	"context"
	"log/slog"
	"time"
)

type Relay struct {
	source    EventSource
	publisher Publisher
	interval  time.Duration
	batchSize int
	logger    *slog.Logger
}

func NewRelay(source EventSource, publisher Publisher, interval time.Duration, logger *slog.Logger) *Relay {
	const defaultBatchSize = 100
	return &Relay{source: source, publisher: publisher, interval: interval, batchSize: defaultBatchSize, logger: logger}
}

func (r *Relay) Run(ctx context.Context) error {
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		r.drain(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (r *Relay) drain(ctx context.Context) {
	for ctx.Err() == nil {
		sent, err := r.source.Dispatch(ctx, r.batchSize, r.publisher.Publish)
		if err != nil {
			r.logger.WarnContext(ctx, "falha ao despachar eventos do outbox", "error", err)
			return
		}
		if sent < r.batchSize {
			return
		}
	}
}
