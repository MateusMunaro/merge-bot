package eventlog

import (
	"context"
	"log/slog"

	"github.com/makershub/mergebot/internal/app"
)

type Publisher struct {
	logger *slog.Logger
}

func NewPublisher(logger *slog.Logger) *Publisher {
	return &Publisher{logger: logger}
}

func (p *Publisher) Publish(ctx context.Context, e app.Event) error {
	p.logger.InfoContext(ctx, "evento de domínio", "id", e.ID, "type", e.Type, "payload", string(e.Payload))
	return nil
}
