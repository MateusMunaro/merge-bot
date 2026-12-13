package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/makershub/mergebot/internal/app"
)

type Outbox struct {
	pool *pgxpool.Pool
}

func NewOutbox(pool *pgxpool.Pool) *Outbox {
	return &Outbox{pool: pool}
}

func (o *Outbox) Dispatch(ctx context.Context, limit int, publish func(context.Context, app.Event) error) (int, error) {
	sent := 0
	err := pgx.BeginFunc(ctx, o.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
SELECT id, event_type, payload, created_at FROM outbox
WHERE dispatched_at IS NULL ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED`, limit)
		if err != nil {
			return err
		}
		events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.Event, error) {
			var e app.Event
			return e, row.Scan(&e.ID, &e.Type, &e.Payload, &e.CreatedAt)
		})
		if err != nil {
			return err
		}
		for _, e := range events {
			if err := publish(ctx, e); err != nil {
				break
			}
			if _, err := tx.Exec(ctx, `UPDATE outbox SET dispatched_at = now() WHERE id = $1`, e.ID); err != nil {
				return err
			}
			sent++
		}
		return nil
	})
	return sent, err
}
