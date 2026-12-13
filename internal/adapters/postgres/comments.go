package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/makershub/mergebot/internal/app"
	"github.com/makershub/mergebot/internal/domain"
)

type Comments struct {
	pool *pgxpool.Pool
}

func NewComments(pool *pgxpool.Pool) *Comments {
	return &Comments{pool: pool}
}

func (c *Comments) FindComment(ctx context.Context, id domain.PRID) (app.StoredComment, bool, error) {
	stored := app.StoredComment{PR: id}
	err := c.pool.QueryRow(ctx, `SELECT comment_id, body_hash FROM pr_comments WHERE pr_id = $1`, id).
		Scan(&stored.CommentID, &stored.BodyHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.StoredComment{}, false, nil
	}
	return stored, err == nil, err
}

func (c *Comments) SaveComment(ctx context.Context, stored app.StoredComment) error {
	_, err := c.pool.Exec(ctx, `
INSERT INTO pr_comments (pr_id, comment_id, body_hash) VALUES ($1, $2, $3)
ON CONFLICT (pr_id) DO UPDATE SET comment_id = EXCLUDED.comment_id, body_hash = EXCLUDED.body_hash`,
		stored.PR, stored.CommentID, stored.BodyHash)
	return err
}
