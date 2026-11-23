package events

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/syncid"
)

// Seal allocates the sync_id once (lock-order step 8) and writes the staged history, outbox and change_log rows (coalesced per entity; seq increments).
func (u *Unit) Seal(ctx context.Context) (int64, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.sealed {
		return u.syncID, nil
	}
	if u.bindLocked(ctx); u.err != nil {
		return 0, u.err
	}
	if len(u.events) == 0 {
		return 0, ErrNothingStaged
	}
	start := clock.From(ctx).Now()
	id, err := syncid.NextSyncID(ctx, u.tx, 1)
	if err != nil {
		u.err = failure("sync_id allocation", err)
		return 0, u.err
	}
	if m := u.deps.Metrics; m != nil {
		m.Timing(ctx, "SyncAllocMs", clock.From(ctx).Now().Sub(start), obs.Dim{Key: "unit", Value: "events"})
	}
	if err := u.insert(ctx, id); err != nil {
		u.err = failure("seal", err)
		return 0, u.err
	}
	u.sealed, u.syncID = true, id
	return id, nil
}

// insert is the only thing allowed after the allocation: one batch of inserts, no other I/O (F00 8.x, S8 R2).
func (u *Unit) insert(ctx context.Context, id int64) error {
	b := &pgx.Batch{}
	for i, e := range u.events {
		if err := u.queueOutbox(b, e, id, i); err != nil {
			return err
		}
		if e.ev.Issue != nil {
			if u.deps.IssueSink == nil {
				return bad("issue history row but no IssueSink registered")
			}
			u.deps.IssueSink(b, IssueInsert{u.ws, e.id, u.group, id, i, e.at, *e.ev.Issue})
		}
	}
	if err := u.queueChanges(b, id); err != nil {
		return err
	}
	return u.exec(ctx, b)
}

// Flush seals a unit that staged events and was not sealed; the db.WithTx wrapper calls it if a Unit was begun.
func (u *Unit) Flush(ctx context.Context) error {
	u.mu.Lock()
	need := !u.sealed && len(u.events) > 0
	u.mu.Unlock()
	if !need {
		return nil
	}
	_, err := u.Seal(ctx)
	return err
}
