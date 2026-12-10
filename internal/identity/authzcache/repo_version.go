package authzcache

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// probeSQL is one statement, one snapshot: the roles epoch (subject nil row), the member epoch, workspaces.status and users.status. The two
// statuses have no epoch of their own, so they are read on every call and overlaid on cached snapshots.
const probeSQL = `SELECT w.status,
  coalesce((SELECT e.authz_epoch FROM authz_epochs e WHERE e.workspace_id = w.id AND e.subject_id = '00000000-0000-0000-0000-000000000000'::uuid), 0)::bigint,
  coalesce((SELECT e.authz_epoch FROM authz_epochs e WHERE e.workspace_id = w.id AND e.subject_id = $2::uuid AND $2::uuid <> '00000000-0000-0000-0000-000000000000'::uuid), 0)::bigint,
  coalesce((SELECT u.status FROM users u WHERE u.id = $2::uuid), '')
FROM workspaces w WHERE w.id = $1`

// probe is the version of what a snapshot is built from. A zero epoch means "no row yet": such a pair is never cached.
type probe struct {
	wsStatus, userStatus string
	roles, subject       int64
}

func (p probe) epochs() reqctx.Epochs { return reqctx.Epochs{Roles: p.roles, Subject: p.subject} }

func readProbe(ctx context.Context, q db.Querier, ws, user uuid.UUID) (p probe, err error) {
	err = q.QueryRow(ctx, probeSQL, ws, user).Scan(&p.wsStatus, &p.roles, &p.subject, &p.userStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrWorkspaceNotVisible
	}
	return p, err
}

// Epochs implements authz.SnapshotLoader: the workspace row and the member row in one query, never cached.
func (l *Loader) Epochs(ctx context.Context, q db.Querier, ws, user uuid.UUID) (reqctx.Epochs, error) {
	if _, _, err := tenant(ctx, ws); err != nil {
		return reqctx.Epochs{}, err
	}
	p, err := readProbe(ctx, q, ws, user)
	return p.epochs(), err
}

// tenant refuses a transaction of another workspace and reports whether the transaction may fill and use the shared cache.
func tenant(ctx context.Context, ws uuid.UUID) (share bool, ti db.TxInfo, err error) {
	ti, ok := db.TxInfoFrom(ctx)
	if !ok {
		return false, ti, nil
	}
	if ti.Workspace != ws {
		return false, ti, ErrTenantMismatch
	}
	return ti.Cacheable(), ti, nil
}

// notOlder fails closed when the stored pair is below the pair this transaction started with (monotone epochs never go back).
func notOlder(ti db.TxInfo, user uuid.UUID, p probe) error {
	if ti.Epochs.Roles > p.roles || (ti.User == user && ti.Epochs.Subject > p.subject) {
		return ErrEpochRewound
	}
	return nil
}

// stable builds at the epochs of p and reads them again afterwards: when a bump raced the build the build runs again (three attempts).
// The result is labelled with the pair read after the build, which equals the pair before it.
func stable[V any](ctx context.Context, l *Loader, kind string, q db.Querier, ws, user uuid.UUID, p probe, build func(probe) (V, error)) (v V, out probe, err error) {
	for range 3 {
		if v, err = build(p); err != nil {
			return v, p, err
		}
		after, err := readProbe(ctx, q, ws, user)
		if err != nil {
			return v, p, err
		}
		if after.roles == p.roles && after.subject == p.subject {
			return v, after, nil
		}
		l.observe(kind, OpRaced, 0)
		p = after
	}
	return v, p, ErrEpochRaced
}
