package flags

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// PgSource is the read-only Postgres Source. It reads the feature_flags_effective view (the only feature_flags access draqen_app has):
// per key, the workspace row when one exists, else the instance default, under the RLS of the tenant transaction: at most one row per
// key, which is all the Engine needs (it prefers the workspace row, then the instance row). Expired rows are returned as they are.
// For uuid.Nil only the instance defaults are returned: the transaction needs a user actor without a workspace in ctx (or the system pool, WithSystemInstance), and an actor
// bound to a workspace fails with ErrWorkspaceActor (the view would show that workspace's override, never the default beneath it).
type PgSource struct {
	r      db.DB
	system bool
}

// PgOption tunes NewPgSource.
type PgOption func(*PgSource)

// WithSystemInstance serves Load(uuid.Nil) on the system pool (the draqen_system role, SELECT on the view only), so the instance defaults need no
// actor: the Engine's start-up and background loads of a worker or scheduler (B52-6). A process without a system pool (the api profile) must not
// set it: its Load(uuid.Nil) keeps needing an actor without a workspace. The system role reads the same view; with no workspace GUC the view shows
// the instance defaults only.
func WithSystemInstance() PgOption { return func(s *PgSource) { s.system = true } }

var _ Source = (*PgSource)(nil)

// ErrWorkspaceActor: Load(uuid.Nil) was called in the context of a workspace actor.
var ErrWorkspaceActor = errors.New("flags: instance defaults cannot be read in a workspace context")

func NewPgSource(r db.DB, opts ...PgOption) (*PgSource, error) {
	if r == nil {
		return nil, errors.New("flags: PgSource needs a db handle")
	}
	s := &PgSource{r: r}
	for _, o := range opts {
		o(s)
	}
	return s, nil
}

const effectiveSQL = `SELECT key, instance_default, is_enabled, rollout_percent, payload, expires_at FROM feature_flags_effective ORDER BY key`

func (s *PgSource) Load(ctx context.Context, ws uuid.UUID) ([]Flag, error) {
	if a, ok := reqctx.ActorFrom(ctx); ok && ws == uuid.Nil && a.WorkspaceID != uuid.Nil {
		return nil, ErrWorkspaceActor
	}
	var out []Flag
	err := s.r.WithTx(ctx, db.TxOptions{Workspace: ws, ReadOnly: true, System: s.system && ws == uuid.Nil}, func(ctx context.Context, tx db.Tx) error {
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
