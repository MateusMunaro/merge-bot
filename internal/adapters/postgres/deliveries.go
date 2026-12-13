package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Deliveries struct {
	pool *pgxpool.Pool
}

func NewDeliveries(pool *pgxpool.Pool) *Deliveries {
	return &Deliveries{pool: pool}
}

func (d *Deliveries) Register(ctx context.Context, deliveryID string) (bool, error) {
	tag, err := d.pool.Exec(ctx, `INSERT INTO webhook_deliveries (delivery_id) VALUES ($1) ON CONFLICT DO NOTHING`, deliveryID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
