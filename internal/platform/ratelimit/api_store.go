package ratelimit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// APIStore is the TxStore of the api profile (decision B46-7): the transaction-only counterpart of PgStore. It has no pool and no state. Every call runs inside
// the request transaction found in ctx (db.WithTx), as draqen_app, through ops.limiter_merge and ops.limiter_add_usage, which are bound to the workspace of that
// transaction: a call without a read-write transaction fails with ErrOutsideTx and writes nothing, and a call that names another workspace than the transaction's
// (or none) is refused here and again in SQL before any write. The bucket arithmetic, the receipts, the age bound of batch ids and the bounded work per call are
// in the database (20260101000755), so every instance of every profile sees one level per bucket, the same one PgStore uses. A batch carries one workspace and at
// most MaxTxItems items; the Engine builds such batches (flush_tx.go).
type APIStore struct{}

// MaxTxItems is the most deltas, or usage rows, one call accepts (the function refuses more).
const MaxTxItems = 64

var (
	// ErrOutsideTx: the call has no read-write request transaction with a workspace in its ctx.
	ErrOutsideTx = errors.New("ratelimit: the api profile has no system pool, so the limiter can only run inside a db.WithTx callback of one workspace")
	// ErrStaleBatch: the batch id is older than the receipt retention (or dated too far ahead), so it is never applied (its receipt may be gone).
	ErrStaleBatch = errors.New("ratelimit: batch id outside the receipt retention window; not applied")
	// ErrBatchMismatch: the batch id was applied before with other content; not applied.
	ErrBatchMismatch = errors.New("ratelimit: batch id reused with other content; not applied")
)

var _ TxStore = (*APIStore)(nil)

// NewAPIStore returns the store; it holds nothing, so any number of values behave as one.
func NewAPIStore() *APIStore { return &APIStore{} }

type apiItem struct {
	W string  `json:"w"`
	K string  `json:"k"`
	I string  `json:"i"`
	D string  `json:"d"`
	C float64 `json:"c"`
	P float64 `json:"p"`
}

// txScope validates the transaction in ctx and returns its workspace and querier.
func txScope(ctx context.Context) (uuid.UUID, db.Querier, error) {
	if err := ctx.Err(); err != nil {
		return uuid.Nil, nil, err
	}
	ti, ok := db.TxInfoFrom(ctx)
	if !ok || ti.Q == nil || !ti.Writes || ti.Workspace == uuid.Nil {
		return uuid.Nil, nil, ErrOutsideTx
	}
	return ti.Workspace, ti.Q, nil
}

// batchArg is the SQL argument of a batch id: NULL for none (an unbatched write has no receipt), else a UUIDv7.
func batchArg(id string) (any, error) {
	if id == "" {
		return nil, nil
	}
	u, err := uuid.Parse(id)
	if err != nil || u.Version() != 7 {
		return nil, invalid("a batch id must be a UUIDv7")
	}
	return u, nil
}

// MergeTx applies every delta in the request transaction (all or nothing with it) and returns one Merged per Delta in input order. All deltas belong to the
// workspace of the transaction and share one Batch (empty: no receipt). A delta with no cost and no Batch is a read (an absent bucket answers 0 and is not
// created). A replayed batch is read, not applied again; a stale or mismatching one is refused with ErrStaleBatch or ErrBatchMismatch.
func (s *APIStore) MergeTx(ctx context.Context, deltas []Delta) ([]Merged, error) {
	if len(deltas) == 0 {
		return []Merged{}, nil
	}
	if len(deltas) > MaxTxItems {
		return nil, invalid("%d deltas in one call, at most %d", len(deltas), MaxTxItems)
	}
	items := make([]apiItem, len(deltas))
	for i, d := range deltas {
		if err := d.valid(); err != nil {
			return nil, err
		}
		if d.Batch != deltas[0].Batch {
			return nil, invalid("one call carries one batch id")
		}
		items[i] = apiItem{d.Key.Workspace.String(), string(d.Key.Kind), d.Key.ID, d.Key.Dim, d.Cost, d.Capacity}
	}
	batch, err := batchArg(deltas[0].Batch)
	if err != nil {
		return nil, err
	}
	ws, q, err := txScope(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range deltas {
		if d.Key.Workspace != ws {
			return nil, invalid("delta of workspace %s in the transaction of workspace %s", d.Key.Workspace, ws)
		}
	}
	return runMerge(ctx, q, deltas, batch, items)
}

func runMerge(ctx context.Context, q db.Querier, deltas []Delta, batch any, items []apiItem) ([]Merged, error) {
	raw, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}
	b := &pgx.Batch{}
	queue(b, apiMergeSQL, batch, string(raw))
	br := q.SendBatch(ctx, b)
	rows, err := br.Query()
	if err != nil {
		_ = br.Close()
		return nil, err
	}
	out := make([]Merged, len(deltas))
	seen := 0
	for rows.Next() {
		var outcome string
		var idx int
		var level *float64
		var at *time.Time
		if err = rows.Scan(&outcome, &idx, &level, &at); err != nil {
			break
		}
		if outcome == "stale" || outcome == "mismatch" {
			rows.Close()
			_ = br.Close()
			if outcome == "stale" {
				return nil, ErrStaleBatch
			}
			return nil, ErrBatchMismatch
		}
		if idx < 0 || idx >= len(out) {
			err = fmt.Errorf("ratelimit: the limiter answered item %d of %d", idx, len(out))
			break
		}
		out[idx] = Merged{Key: deltas[idx].Key, Level: deref(level), At: utc(deref(at))}
		seen++
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	if err == nil && seen != len(out) {
		err = fmt.Errorf("ratelimit: the limiter answered %d of %d items", seen, len(out))
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

func deref[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

const apiMergeSQL = `SELECT outcome, idx, bucket_level, merged_at FROM ops.limiter_merge($1::uuid, $2::jsonb)`
