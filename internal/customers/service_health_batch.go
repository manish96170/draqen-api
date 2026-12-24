package customers

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// page reads the next ids of the workspace and processes them in the same transaction.
func (j HealthJob) page(ctx context.Context, tx db.Tx, ws uuid.UUID, p HealthPayload, after uuid.UUID, size int) ([]uuid.UUID, batchOut, error) {
	var ids []uuid.UUID
	var err error
	ids, err = uuidsOf(ctx, tx, sqlHealthNextAll, ws, after, size) // every customer: a compute pass also clears the ones that can no longer be scored
	if err != nil || len(ids) == 0 {
		return ids, batchOut{}, err
	}
	if j.AfterPage != nil {
		j.AfterPage()
	}
	o, err := j.batch(ctx, tx, ws, p, ids)
	if o.stale {
		return nil, o, err
	}
	return ids, o, err
}

// batch is one transaction: config lock (shared), config check, row locks, compute, save, events.
func (j HealthJob) batch(ctx context.Context, tx db.Tx, ws uuid.UUID, p HealthPayload, ids []uuid.UUID) (batchOut, error) {
	var o batchOut
	if err := lockHealth(ctx, tx, ws, true); err != nil {
		return o, err
	}
	if j.AfterConfigLock != nil {
		j.AfterConfigLock()
	}
	cfg, err := loadHealthConfig(ctx, tx, ws)
	if err != nil {
		return o, err
	}
	clearing := p.Mode == HealthModeClear
	// a CLEAR job is stale only when health is enabled again (a later edit while disabled must not cancel it); a compute job is also pinned to its config version
	if clearing && cfg.Config.Enabled || !clearing && (!cfg.Config.Enabled || p.ConfigVersion != 0 && p.ConfigVersion != cfg.Config.Version) {
		o.stale = true // an obsolete job, or health switched meanwhile: it writes nothing
		return o, nil
	}
	o, err = j.process(ctx, tx, ws, cfg.Config, clearing, ids)
	if err == nil && j.AfterApply != nil {
		err = j.AfterApply()
	}
	return o, err
}

// process is the one-statement-lock protocol of a page: lockPage is the ONLY lock statement and its rows are the authoritative state at lock time (row
// locks are held to commit, so no lifecycle change can follow). Held rows are classified: scoreable (and not clearing) rows are scored from signals read
// AFTER the lock; every other row with a stored health value is cleared (no revision bump, no event). Ids that exist but were not returned are skipped and
// stay in the result next to the applied rows. A restore AFTER the page committed is not revisited by this run: the next recompute scores it.
func (j HealthJob) process(ctx context.Context, tx db.Tx, ws uuid.UUID, cfg HealthConfig, clearing bool, ids []uuid.UUID) (batchOut, error) {
	var o batchOut
	rows, skipped, err := lockPage(ctx, tx, ws, ids)
	if err != nil {
		return o, err
	}
	o.skipped = skipped
	var score []HealthRow
	var clear []uuid.UUID
	for _, r := range rows {
		switch {
		case r.Scoreable && !clearing:
			score = append(score, r)
		case r.HasHealth:
			clear = append(clear, r.ID)
		}
	}
	if len(clear) > 0 {
		if o.written, err = clearHealth(ctx, tx, ws, clear); err != nil {
			return o, err
		}
	}
	if len(score) == 0 {
		return o, nil
	}
	sc, err := j.compute(ctx, tx, ws, cfg, score)
	o.written += sc.written
	o.crossed = sc.crossed
	return o, err
}

func (j HealthJob) compute(ctx context.Context, tx db.Tx, ws uuid.UUID, cfg HealthConfig, rows []HealthRow) (batchOut, error) {
	var o batchOut
	held := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		held[i] = r.ID
	}
	now := clock.From(ctx).Now().UTC()
	window := time.Duration(cfg.WindowDays) * 24 * time.Hour
	since := now.Add(-window)
	sig, err := loadSignals(ctx, tx, ws, held, since, since.Add(window/2)) // after the lock: a fresh snapshot
	if err != nil {
		return o, err
	}
	return j.apply(ctx, tx, ws, cfg, rows, sig, now)
}
