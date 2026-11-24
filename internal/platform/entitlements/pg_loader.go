package entitlements

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// txRunner is db.DB itself: db.WithTx is the call the lockorder lint knows opens a fresh transaction, so the loader (reached from the
// usage meter's flush goroutine through the entitlement engine) is analysed as its own transaction, not as an unprovable goroutine.
type txRunner = db.DB

// PgLoader is the Postgres Source: one repeatable-read, read-only tenant transaction reads workspace_plans,
// feature_registry, plan_entitlements and workspace_entitlement_overrides, so a snapshot is internally consistent. Any read error is
// returned (the Engine then denies); a workspace without a workspace_plans row yields an empty PlanKey (every key denied).
type PgLoader struct {
	r     txRunner
	clk   clock.Clock
	grace int
}

var _ Source = (*PgLoader)(nil)

// PgOption configures a PgLoader.
type PgOption func(*PgLoader)

// WithGraceDays sets the instance default grace window for a workspace_plans row whose grace_days is NULL (06 13.4: 14 hosted, 30 licensed).
func WithGraceDays(days int) PgOption {
	return func(l *PgLoader) {
		if days >= 0 {
			l.grace = days
		}
	}
}

func NewPgLoader(r txRunner, c clock.Clock, opts ...PgOption) (*PgLoader, error) {
	if isNil(r) || isNil(c) {
		return nil, errors.New("entitlements: PgLoader needs a db handle and a clock")
	}
	l := &PgLoader{r: r, clk: c, grace: DefaultGraceDays}
	for _, o := range opts {
		o(l)
	}
	return l, nil
}

func (l *PgLoader) Load(ctx context.Context, ws uuid.UUID) (Snapshot, error) {
	if ws == uuid.Nil {
		return Snapshot{}, errors.New("entitlements: workspace required")
	}
	var snap Snapshot
	o := db.TxOptions{Workspace: ws, ReadOnly: true, Isolation: pgx.RepeatableRead}
	err := l.r.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) (err error) {
		snap = Snapshot{}
		if snap.Features, err = features(ctx, tx); err != nil {
			return err
		}
		plan, found, err := effectivePlan(ctx, tx, ws, l.clk.Now(), l.grace)
		if err != nil || !found {
			return err
		}
		snap.PlanKey, snap.Expires = plan.key, plan.until
		if snap.Plan, err = planValues(ctx, tx, plan.key); err != nil {
			return err
		}
		snap.Overrides, err = overrides(ctx, tx, ws)
		return err
	})
	if err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}
