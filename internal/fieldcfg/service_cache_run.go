package fieldcfg

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

// Recompute folds and stores the context if its row is older than the epoch (a row already at or past minEpoch is returned as is). Concurrent
// callers of one (workspace, team, type) share one run; the run is detached from the first caller's cancellation, and a caller whose epoch is
// newer than the shared result runs again, so a bump during a flight is never served stale.
func (c *Cache) Recompute(ctx context.Context, ws, team uuid.UUID, issueType *uuid.UUID, minEpoch int64) (*Effective, error) {
	fk := tenantcache.Key(ws, "fields.recompute", team.String(), typeKey(issueType))
	if err := tenantcache.Guard(fk); err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		ch := c.flight.DoChan(fk, func() (any, error) {
			rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recomputeTimeout)
			defer cancel()
			return c.run(rctx, ws, team, issueType)
		})
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case r := <-ch:
			if r.Err != nil {
				return nil, r.Err
			}
			if e := r.Val.(*Effective); e.Epoch >= minEpoch {
				return e, nil
			}
		}
	}
	return nil, ErrStaleEpoch
}

// ErrStaleEpoch: two recomputes in a row finished below the epoch the caller read; the caller retries the request.
var ErrStaleEpoch = errors.New("fieldcfg: effective config older than the workspace epoch")

func (c *Cache) run(ctx context.Context, ws, team uuid.UUID, issueType *uuid.UUID) (*Effective, error) {
	var out *Effective
	err := c.db.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		if err := c.store.Lock(ctx, tx, ws, team, issueType); err != nil {
			return err
		}
		epoch, err := c.store.Epoch(ctx, tx, ws)
		if err != nil {
			return err
		}
		row, err := c.store.Get(ctx, tx, ws, team, issueType)
		if err != nil {
			return err
		}
		if row != nil && row.Epoch >= epoch {
			out = row.effective(team, issueType)
			return nil
		}
		e, err := c.folder.Effective(ctx, tx, ws, team, issueType)
		if err != nil {
			return err
		}
		e.Epoch = epoch
		if err = c.store.Put(ctx, tx, ws, team, issueType, rowOf(e)); err != nil {
			return err
		}
		out = e
		return nil
	})
	return out, err
}

func rowOf(e *Effective) CacheRow {
	return CacheRow{Items: e.Items, Defs: e.Defs, Sources: e.Sources, Epoch: e.Epoch, ETag: e.ETag}
}

func (r *CacheRow) effective(team uuid.UUID, issueType *uuid.UUID) *Effective {
	return &Effective{TeamID: team, IssueTypeID: issueType, Items: r.Items, Defs: r.Defs, Sources: r.Sources, ETag: r.ETag, Epoch: r.Epoch}
}
