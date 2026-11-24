package usage

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// txRunner is the part of db.DB the adapters use: one transaction per workspace through the sanctioned wrapper (tenant context, retries).
type txRunner interface {
	WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error
}

// PgSink is the Postgres Sink over usage_counters. Upsert runs one transaction per workspace (tenant context of that workspace); a receipt
// row (idempotency_keys, scope usage.flush, key = Batch) commits with the counters, so a retry of a batch whose commit was ambiguous, or
// that failed after some workspaces committed, counts each workspace once.
type PgSink struct{ r txRunner }

var _ Sink = (*PgSink)(nil)

func NewPgSink(r txRunner) (*PgSink, error) {
	if isNil(r) {
		return nil, errors.New("usage: PgSink needs a txRunner")
	}
	return &PgSink{r: r}, nil
}

const (
	receiptScope = "usage.flush"
	maxBatchLen  = 255
)

func (s *PgSink) Upsert(ctx context.Context, rows []Row) error {
	if len(rows) == 0 {
		return nil
	}
	groups, err := group(rows)
	if err != nil {
		return err
	}
	for _, g := range groups {
		err := s.r.WithTx(ctx, db.TxOptions{Workspace: g.ws}, func(ctx context.Context, tx db.Tx) error { return applyGroup(ctx, tx, g) })
		if err != nil {
			return err
		}
	}
	return nil
}

func applyGroup(ctx context.Context, tx db.Tx, g wsGroup) error {
	h := hashRows(g.rows)
	var stored []byte
	err := scanSQL(ctx, tx, `INSERT INTO idempotency_keys (workspace_id, credential_ref, scope, key, request_hash, state, applied)
		VALUES ($1, 'system', $2, $3, $4, 'completed', true) ON CONFLICT DO NOTHING RETURNING request_hash`,
		[]any{g.ws, receiptScope, g.batch, h}, &stored)
	if errors.Is(err, pgx.ErrNoRows) { // applied before: the same content is a replay, other content is a reused id (refused)
		var same bool
		if err := scanSQL(ctx, tx, `SELECT request_hash = $4 FROM idempotency_keys
			WHERE workspace_id = $1 AND credential_ref = 'system' AND scope = $2 AND key = $3`, []any{g.ws, receiptScope, g.batch, h}, &same); err != nil {
			return err
		}
		if !same {
			return errors.New("usage: batch id reused with different rows")
		}
		return nil
	}
	if err != nil {
		return err
	}
	var m, p, d, k []string
	var v []int64
	for _, r := range g.rows {
		m, p, d, k, v = append(m, r.Metric), append(p, r.Period.Format("2006-01-02")), append(d, r.Dimension), append(k, r.Kind), append(v, r.Value)
	}
	return execSQL(ctx, tx, upsertSQL, g.ws, m, p, d, k, v)
}

const upsertSQL = `INSERT INTO usage_counters (workspace_id, metric, period_start, dimension, kind, value)
SELECT $1, m, p::date, d, k, v FROM unnest($2::text[], $3::text[], $4::text[], $5::text[], $6::bigint[]) AS t(m, p, d, k, v)
ON CONFLICT (workspace_id, metric, period_start, dimension) DO UPDATE SET last_flushed_at = now(), value = CASE
  WHEN usage_counters.kind = 'gauge' THEN EXCLUDED.value
  WHEN EXCLUDED.value > 9223372036854775807 - usage_counters.value THEN 9223372036854775807
  ELSE usage_counters.value + EXCLUDED.value END`
