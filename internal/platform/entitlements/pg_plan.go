package entitlements

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// FallbackPlan is the plan after a paid period ends (F25 RULE-24: Free limits, data never deleted).
const FallbackPlan = "free"

// DefaultGraceDays is the grace window of a past_due or grace row without its own grace_days (06 13.4 hosted default; a licensed instance
// passes 30 with WithGraceDays). It is a setting, not a constant of the rules: the row value wins.
const DefaultGraceDays = 14

type effective struct {
	key   string
	until time.Time // first instant the answer changes; zero = never
}

type planRow struct {
	plan, status              string
	until, trialEnd, cancelAt *time.Time
	graceDays                 *int
}

// effectivePlan applies the lifecycle of workspace_plans (06 13.4). active and trialing end at valid_until and trial_ends_at; past_due and
// grace keep the plan for grace_days after valid_until (a row without valid_until has no anchor and is Free); canceled keeps it until
// cancel_effective_at; expired is Free. The returned until is the instant the answer changes, so the cache can stop there.
func effectivePlan(ctx context.Context, tx db.Tx, ws uuid.UUID, now time.Time, defGrace int) (effective, bool, error) {
	var p planRow
	b := &pgx.Batch{}
	b.Queue(`SELECT plan_key, status, valid_until, trial_ends_at, cancel_effective_at, grace_days FROM workspace_plans WHERE workspace_id = $1`, ws)
	br := tx.SendBatch(ctx, b)
	err := br.QueryRow().Scan(&p.plan, &p.status, &p.until, &p.trialEnd, &p.cancelAt, &p.graceDays)
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return effective{}, false, nil
	}
	if err != nil {
		return effective{}, false, err
	}
	return p.resolve(now, defGrace), true, nil
}

func (p planRow) resolve(now time.Time, defGrace int) effective {
	free := effective{key: FallbackPlan}
	until := func(t *time.Time) (effective, bool) {
		if t == nil {
			return effective{key: p.plan}, true
		}
		return effective{key: p.plan, until: *t}, t.After(now)
	}
	var e effective
	var ok bool
	switch p.status {
	case "canceled":
		if p.cancelAt == nil {
			return free
		}
		e, ok = until(p.cancelAt)
	case "trialing":
		e, ok = until(p.trialEnd)
	case "past_due", "grace":
		if p.until == nil {
			return free
		}
		days := defGrace
		if p.graceDays != nil {
			days = *p.graceDays
		}
		end := p.until.AddDate(0, 0, days)
		e, ok = until(&end)
	case "expired":
		return free
	default:
		e, ok = until(p.until)
	}
	if !ok {
		return free
	}
	return e
}
