package flags

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// PgSource is the read-only Postgres Source. It reads the feature_flags_effective view (the only feature_flags access draqen_app has):
// per key, the workspace row when one exists, else the instance default, under the RLS of the tenant transaction. For uuid.Nil only the
// instance defaults are returned, and the transaction then needs a user actor in ctx (no tenant is named).
type PgSource struct{ r db.DB }

var _ Source = (*PgSource)(nil)

func NewPgSource(r db.DB) (*PgSource, error) {
	if r == nil {
		return nil, errors.New("flags: PgSource needs a db handle")
	}
	return &PgSource{r: r}, nil
}

const effectiveSQL = `SELECT key, instance_default, is_enabled, rollout_percent, payload, expires_at FROM feature_flags_effective ORDER BY key`

func (s *PgSource) Load(ctx context.Context, ws uuid.UUID) ([]Flag, error) {
	var out []Flag
	err := s.r.WithTx(ctx, db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		out = nil
		b := &pgx.Batch{}
		b.Queue(effectiveSQL)
		br := tx.SendBatch(ctx, b) // the one-statement batch is the sanctioned SQL sink of platform code (rawsqllint)
		defer func() { _ = br.Close() }()
		rows, err := br.Query()
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var f Flag
			var instance bool
			var pct int16
			var payload []byte
			if err := rows.Scan(&f.Key, &instance, &f.Enabled, &pct, &payload, &f.ExpiresAt); err != nil {
				return err
			}
			f.Rollout, f.Payload = int(pct), payload
			if !instance {
				f.Workspace = ws
			}
			out = append(out, f)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
