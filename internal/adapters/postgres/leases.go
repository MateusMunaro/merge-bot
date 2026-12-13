package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/makershub/mergebot/internal/app"
)

type Leases struct {
	pool *pgxpool.Pool
}

func NewLeases(pool *pgxpool.Pool) *Leases {
	return &Leases{pool: pool}
}

func (l *Leases) Acquire(ctx context.Context, branch, holder string, ttl time.Duration) (app.Lease, bool, error) {
	const query = `
INSERT INTO branch_leases (branch, holder, token, expires_at)
VALUES ($1, $2, nextval('lease_token_seq'), now() + make_interval(secs => $3))
ON CONFLICT (branch) DO UPDATE
SET holder = EXCLUDED.holder, token = EXCLUDED.token, expires_at = EXCLUDED.expires_at
WHERE branch_leases.expires_at < now() OR branch_leases.holder = EXCLUDED.holder
RETURNING token`
	var token int64
	err := l.pool.QueryRow(ctx, query, branch, holder, ttl.Seconds()).Scan(&token)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Lease{}, false, nil
	}
	if err != nil {
		return app.Lease{}, false, err
	}
	return app.Lease{Branch: branch, Holder: holder, Token: token}, true, nil
}

func (l *Leases) Release(ctx context.Context, lease app.Lease) error {
	_, err := l.pool.Exec(ctx, `DELETE FROM branch_leases WHERE branch = $1 AND token = $2`, lease.Branch, lease.Token)
	return err
}
