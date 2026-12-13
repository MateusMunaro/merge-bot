package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/makershub/mergebot/internal/domain"
)

type MergeFailures struct {
	pool *pgxpool.Pool
}

func NewMergeFailures(pool *pgxpool.Pool) *MergeFailures {
	return &MergeFailures{pool: pool}
}

func (m *MergeFailures) LastFailure(ctx context.Context, id domain.PRID) (domain.MergeFailure, bool, error) {
	var failure domain.MergeFailure
	err := m.pool.QueryRow(ctx, `SELECT head_sha, reason FROM merge_failures WHERE pr_id = $1`, id).
		Scan(&failure.HeadSHA, &failure.Reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.MergeFailure{}, false, nil
	}
	return failure, err == nil, err
}

func (m *MergeFailures) RecordFailure(ctx context.Context, id domain.PRID, failure domain.MergeFailure) error {
	_, err := m.pool.Exec(ctx, `
INSERT INTO merge_failures (pr_id, head_sha, reason, failed_at) VALUES ($1, $2, $3, now())
ON CONFLICT (pr_id) DO UPDATE SET head_sha = EXCLUDED.head_sha, reason = EXCLUDED.reason, failed_at = EXCLUDED.failed_at`,
		id, failure.HeadSHA, failure.Reason)
	return err
}
