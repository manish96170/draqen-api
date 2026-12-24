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
	if clearing {
		return j.clear(ctx, tx, ws, ids)
	}
	o, err = j.compute(ctx, tx, ws, cfg.Config, ids)
	if err == nil && j.AfterApply != nil {
		err = j.AfterApply()
	}
	return o, err
}

func (j HealthJob) clear(ctx context.Context, tx db.Tx, ws uuid.UUID, ids []uuid.UUID) (batchOut, error) {
	var o batchOut
	held, err := uuidsOf(ctx, tx, sqlHealthLockAll, ws, ids)
	if err != nil {
		return o, err
	}
	have := map[uuid.UUID]bool{}
	for _, id := range held {
		have[id] = true
	}
	for _, id := range ids {
		if !have[id] {
			o.skipped = append(o.skipped, id)
		}
	}
	if len(held) == 0 {
		return o, nil
	}
	o.written = len(held)
	return o, clearHealth(ctx, tx, ws, held)
}

func (j HealthJob) compute(ctx context.Context, tx db.Tx, ws uuid.UUID, cfg HealthConfig, ids []uuid.UUID) (batchOut, error) {
	var o batchOut
	if err := clearUnscoreable(ctx, tx, ws, ids); err != nil {
		return o, err
	}
	rows, skipped, err := lockHealthRows(ctx, tx, ws, ids)
	if err != nil {
		return o, err
	}
	o.skipped = skipped
	if len(rows) == 0 {
		return o, nil
	}
	held := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		held[i] = r.ID
	}
	now := clock.From(ctx).Now().UTC()
	window := time.Duration(cfg.WindowDays) * 24 * time.Hour
	since := now.Add(-window)
	sig, err := loadSignals(ctx, tx, ws, held, since, since.Add(window/2)) // a LATER statement than the locks: a fresh snapshot
	if err != nil {
		return o, err
	}
	return j.apply(ctx, tx, ws, cfg, rows, sig, now)
}
