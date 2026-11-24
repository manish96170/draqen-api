package entitlements

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// txRunner is the part of db.DB the loader uses.
type txRunner interface {
	WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error
}

// PgLoader is the Postgres Source: one repeatable-read, read-only tenant transaction reads workspace_plans,
// feature_registry, plan_entitlements and workspace_entitlement_overrides, so a snapshot is internally consistent. Any read error is
// returned (the Engine then denies); a workspace without a workspace_plans row yields an empty PlanKey (every key denied).
type PgLoader struct {
	r   txRunner
	clk clock.Clock
}

var _ Source = (*PgLoader)(nil)

func NewPgLoader(r txRunner, c clock.Clock) (*PgLoader, error) {
	if isNil(r) || isNil(c) {
		return nil, errors.New("entitlements: PgLoader needs a db handle and a clock")
	}
	return &PgLoader{r: r, clk: c}, nil
}

// FallbackPlan: the plan after a paid period ends (UNAPPROVED, F25 8.3 leaves it open).
const FallbackPlan = "free"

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
		plan, found, err := effectivePlan(ctx, tx, ws, l.clk.Now())
		if err != nil || !found {
			return err
		}
		snap.PlanKey = plan
		if snap.Plan, err = planValues(ctx, tx, plan); err != nil {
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

// effectivePlan: an ended period or trial falls back to FallbackPlan unless the plan is in its grace window.
func effectivePlan(ctx context.Context, tx db.Tx, ws uuid.UUID, now time.Time) (string, bool, error) {
	var plan, status string
	var until, trialEnd *time.Time
	b := &pgx.Batch{}
	b.Queue(`SELECT plan_key, status, valid_until, trial_ends_at FROM workspace_plans WHERE workspace_id = $1`, ws)
	br := tx.SendBatch(ctx, b)
	err := br.QueryRow().Scan(&plan, &status, &until, &trialEnd)
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	ended := func(t *time.Time) bool { return t != nil && !t.After(now) }
	switch {
	case status == "expired" || status == "canceled":
		return FallbackPlan, true, nil
	case status == "trialing" && ended(trialEnd):
		return FallbackPlan, true, nil
	case status != "grace" && ended(until):
		return FallbackPlan, true, nil
	}
	return plan, true, nil
}
