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

// MinRetention is the shortest object-lock term of an anchor (F22 RULE-6: compliance retention of at least one year).
const MinRetention = 365 * 24 * time.Hour

// ErrLockReceipt: the store's receipt for an anchor object does not show the requested retention.
var ErrLockReceipt = errors.New("audit: anchor object is not locked as required")

// AnchorConfig adds the store and the object-lock term to Config. Retention must be at least MinRetention and the store must declare the
// capabilities object_lock (S3 Object Lock COMPLIANCE, portability.md row 9) and conditional_put; the receipt of every put is checked against the
// term. There is no opt-out: the port cannot prove that a sink without a lock is write-once, so a sink without object_lock is refused. The
// `witness` degrade of portability 3.3 (a second sink, no WORM claim) is a proposal awaiting owner and is not implemented. The port's receipt has
// a retention date and no mode: that the lock is compliance mode is the contract of the capability, which the adapter units (I50, I51) must keep.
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
	if d == nil || cfg.Store == nil || cfg.Retention < 0 || cfg.Retention < MinRetention || (cfg.Store != nil && (!cfg.Store.Caps().Has(objectstore.CapObjectLock) || !cfg.Store.Caps().Has(objectstore.CapConditionalPut))) || err != nil {
		return nil, errors.New("audit: anchorer needs a database, a store, a retention of at least one year, a store with object_lock and conditional_put, and valid limits")
	}
	cfg.Config = c
	return &Anchorer{d: d, cfg: cfg}, nil
}

// Run anchors every workspace whose sealed head is ahead of its last written anchor, or that has an unfinished anchor. One failing workspace
// does not stop the others and cannot starve them (eachWorkspace); the first error is returned.
func (a *Anchorer) Run(ctx context.Context) (Result, error) {
	var res Result
	var first error
	err := eachWorkspace(ctx, a.d, a.cfg.Config, qAnchorWS, func(ws uuid.UUID) bool {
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
		return ctx.Err() == nil
	})
	if err != nil {
		return res, err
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
