package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/makershub/mergebot/internal/app"
)

const EventDecisionRecorded = "decision.recorded"

type Decisions struct {
	pool *pgxpool.Pool
}

func NewDecisions(pool *pgxpool.Pool) *Decisions {
	return &Decisions{pool: pool}
}

func (d *Decisions) Record(ctx context.Context, record app.DecisionRecord) error {
	verdicts, err := json.Marshal(record.Decision.Verdicts)
	if err != nil {
		return fmt.Errorf("serializar veredictos: %w", err)
	}
	payload, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("serializar decisão: %w", err)
	}
	fingerprint := record.Fingerprint()
	pr := record.Decision.PullRequest
	return pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(pr.ID)); err != nil {
			return err
		}
		var unchanged bool
		err := tx.QueryRow(ctx, `
SELECT COALESCE((SELECT fingerprint = $2 FROM decision_log WHERE pr_id = $1 ORDER BY id DESC LIMIT 1), false)`,
			pr.ID, fingerprint).Scan(&unchanged)
		if err != nil || unchanged {
			return err
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO decision_log (pr_id, head_sha, destination_branch, policy_version, mode, state, action, result, detail, verdicts, fingerprint, recorded_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
			pr.ID, pr.HeadSHA, pr.DestinationBranch, record.Decision.PolicyVersion, record.Mode,
			record.Decision.State, record.Decision.Action, record.Result, record.Detail, verdicts, fingerprint, record.RecordedAt); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO outbox (event_type, payload) VALUES ($1, $2)`, EventDecisionRecorded, payload)
		return err
	})
}
