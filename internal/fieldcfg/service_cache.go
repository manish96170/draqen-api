package fieldcfg

import (
	"container/list"
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

// LRUSize is the entry bound of the process cache (F06 8.6).
const LRUSize = 2000

const recomputeTimeout = 10 * time.Second

// ErrBadCache: a mandatory port of the cache is nil.
var ErrBadCache = errors.New("fieldcfg: cache needs a DB, a store and a folder")

// CacheRow is one effective_field_configs row.
type CacheRow struct {
	Items   []Resolved
	Defs    []CustomDef
	Sources map[string]SourceMap
	Epoch   int64
	ETag    string
}

// CacheStore reads and writes effective_field_configs and the workspace fields epoch. Every call is scoped by workspace.
type CacheStore interface {
	Epoch(ctx context.Context, q db.Querier, ws uuid.UUID) (int64, error)
	// Get returns nil, nil for a never-computed context.
	Get(ctx context.Context, q db.Querier, ws, team uuid.UUID, issueType *uuid.UUID) (*CacheRow, error)
	// Lock takes the transaction-scoped single-flight lock of the context; it blocks until the holder commits.
	Lock(ctx context.Context, tx db.Tx, ws, team uuid.UUID, issueType *uuid.UUID) error
	// Put upserts the row unless a row of a newer epoch is already stored.
	Put(ctx context.Context, q db.Querier, ws, team uuid.UUID, issueType *uuid.UUID, row CacheRow) error
}

// Folder is the uncached fold (Service).
type Folder interface {
	Effective(ctx context.Context, q db.Querier, ws, team uuid.UUID, issueType *uuid.UUID) (*Effective, error)
}

// Cache is the effective-config cache (RULE-52): a hit needs the stored epoch to equal the workspace fields epoch; a miss or stale row recomputes
// inline under a lock, once per context across processes (advisory lock) and per process (single flight). Returned values are shared and must
// be treated as read only.
type Cache struct {
	db     db.DB
	store  CacheStore
	folder Folder
	flight singleflight.Group
	mu     sync.Mutex
	lru    *list.List
	byKey  map[string]*list.Element
}

// NewCache rejects a nil port: a cache that cannot recompute must not serve.
func NewCache(d db.DB, s CacheStore, f Folder) (*Cache, error) {
	if d == nil || s == nil || f == nil {
		return nil, ErrBadCache
	}
	return &Cache{db: d, store: s, folder: f, lru: list.New(), byKey: map[string]*list.Element{}}, nil
}

func typeKey(t *uuid.UUID) string {
	if t == nil {
		return "-"
	}
	return t.String()
}

// Effective returns the folded configuration of (team, issue type) at the current fields epoch. It reads in its own short read transaction of the
// workspace and releases the connection before any recompute, so a request must call it outside its own transaction: a recompute inside a
// request transaction would need a second connection while holding the first and could exhaust the pool under a cold start.
func (c *Cache) Effective(ctx context.Context, ws, team uuid.UUID, issueType *uuid.UUID) (*Effective, error) {
	var epoch int64
	var row *CacheRow
	err := c.db.WithTx(ctx, db.TxOptions{ReadOnly: true, Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		var err error
		if epoch, err = c.store.Epoch(ctx, tx, ws); err != nil {
			return err
		}
		row, err = c.store.Get(ctx, tx, ws, team, issueType)
		return err
	})
	if err != nil {
		return nil, err
	}
	key := tenantcache.Key(ws, "fields.effective", team.String(), typeKey(issueType), strconv.FormatInt(epoch, 10))
	if err = tenantcache.Guard(key); err != nil {
		return nil, err
	}
	if e := c.get(key); e != nil {
		return e, nil
	}
	if row != nil && row.Epoch == epoch {
		return c.put(key, row.effective(team, issueType)), nil
	}
	e, err := c.Recompute(ctx, ws, team, issueType, epoch)
	if err != nil {
		return nil, err
	}
	k2 := tenantcache.Key(ws, "fields.effective", team.String(), typeKey(issueType), strconv.FormatInt(e.Epoch, 10))
	if err = tenantcache.Guard(k2); err != nil {
		return nil, err
	}
	return c.put(k2, e), nil
}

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
