package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/makershub/mergebot/internal/app"
	"github.com/makershub/mergebot/internal/domain"
)

type PendingMerges struct {
	pool *pgxpool.Pool
}

func NewPendingMerges(pool *pgxpool.Pool) *PendingMerges {
	return &PendingMerges{pool: pool}
}

const pendingColumns = `pr_id, head_sha, lease_branch, lease_holder, lease_token, started_at`

func (s *PendingMerges) SavePending(ctx context.Context, p app.PendingMerge) error {
	_, err := s.pool.Exec(ctx, `
INSERT INTO pending_merges (`+pendingColumns+`)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (pr_id) DO UPDATE
SET head_sha = EXCLUDED.head_sha, lease_branch = EXCLUDED.lease_branch, lease_holder = EXCLUDED.lease_holder,
    lease_token = EXCLUDED.lease_token, started_at = EXCLUDED.started_at`,
		p.PR, p.HeadSHA, p.Lease.Branch, p.Lease.Holder, p.Lease.Token, p.StartedAt)
	return err
}

func (s *PendingMerges) FindPending(ctx context.Context, id domain.PRID) (app.PendingMerge, bool, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+pendingColumns+` FROM pending_merges WHERE pr_id = $1`, id)
	p, err := scanPending(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.PendingMerge{}, false, nil
	}
	return p, err == nil, err
}

func (s *PendingMerges) DeletePending(ctx context.Context, id domain.PRID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM pending_merges WHERE pr_id = $1`, id)
	return err
}

func (s *PendingMerges) ListPending(ctx context.Context) ([]app.PendingMerge, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+pendingColumns+` FROM pending_merges ORDER BY started_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.PendingMerge, error) {
		return scanPending(row)
	})
}

func scanPending(row pgx.Row) (app.PendingMerge, error) {
	var p app.PendingMerge
	err := row.Scan(&p.PR, &p.HeadSHA, &p.Lease.Branch, &p.Lease.Holder, &p.Lease.Token, &p.StartedAt)
	return p, err
}
