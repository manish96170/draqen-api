package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// ErrAnchorConflict: the object store already holds a different body under the key of a pending anchor. The anchor is marked failed and no
// later anchor is created for the workspace until an operator resolves it (a planted or altered object is exactly what the anchor exists to show).
var ErrAnchorConflict = errors.New("audit: anchor object exists with another body")

// AnchorConfig adds the store and the object-lock term to Config. Retention 0 writes without a lock (on-prem sinks without object lock); a
// positive term needs the store capability object_lock and fails closed without it. The store must support conditional_put.
type AnchorConfig struct {
	Config
	Store     objectstore.Store
	Retention time.Duration
}

// Anchorer writes one anchor per workspace and hour over sealed rows only.
type Anchorer struct {
	d   db.DB
	cfg AnchorConfig
}

func NewAnchorer(d db.DB, cfg AnchorConfig) (*Anchorer, error) {
	c, err := normalize(cfg.Config)
	if d == nil || cfg.Store == nil || cfg.Retention < 0 || err != nil {
		return nil, errors.New("audit: anchorer needs a database, a store, a non-negative retention and valid limits")
	}
	cfg.Config = c
	return &Anchorer{d: d, cfg: cfg}, nil
}

// Run anchors every workspace whose sealed head is ahead of its last written anchor, or that has an unfinished anchor. One failing workspace
// does not stop the others; the first error is returned.
func (a *Anchorer) Run(ctx context.Context) (Result, error) {
	var ids []uuid.UUID
	err := a.d.WithTx(ctx, sysTx(a.cfg.Config), func(ctx context.Context, tx db.Tx) error {
		ids = ids[:0]
		rows, err := tx.Query(ctx, qAnchorWS, a.cfg.MaxWorkspaces)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	})
	if err != nil {
		return Result{}, err
	}
	var res Result
	var first error
	for _, ws := range ids {
		res.Workspaces++
		wrote, err := a.AnchorWorkspace(ctx, ws)
		if wrote {
			res.Batches++
		}
		if err != nil {
			res.Failed++
			slog.WarnContext(ctx, "audit: anchoring failed", "workspace", ws, "error", err)
			if first == nil {
				first = fmt.Errorf("workspace %s: %w", ws, err)
			}
		}
	}
	return res, first
}

// AnchorWorkspace finishes an unfinished anchor of ws or, when there is none, creates the anchor of the sealed head and writes it. wrote is true
// when an anchor reached the state written in this call.
func (a *Anchorer) AnchorWorkspace(ctx context.Context, ws uuid.UUID) (wrote bool, err error) {
	var todo *anchorRow
	now := a.cfg.Clock.Now()
	err = a.d.WithTx(ctx, sysTx(a.cfg.Config), func(ctx context.Context, tx db.Tx) error {
		var e error
		todo, e = a.plan(ctx, tx, ws, now)
		return e
	})
	if err != nil || todo == nil {
		return false, err
	}
	info, err := a.put(ctx, todo, now)
	if err != nil {
		return false, err
	}
	err = a.d.WithTx(ctx, sysTx(a.cfg.Config), func(ctx context.Context, tx db.Tx) error { return markWritten(ctx, tx, todo, info) })
	return err == nil, err
}
