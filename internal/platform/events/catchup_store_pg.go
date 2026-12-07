package events

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// The state lives in last_relayed_ref of the stream's row of outbox_relay_state (system role only, no migration). The read is bounded by workspace, queue
// topics and group IN SQL, before the page limit, and by position only: created_at says nothing about a row's neighbours (a time-keyed event carries its
// occurrence time), so no creation window may decide which positions the tip can pass.
const (
	posExpr    = `(coalesce(sync_id, 0), seq, (extract(epoch from created_at) * 1000000)::bigint)`
	catchupSQL = `SELECT id, created_at, type, coalesce(sync_id, 0), seq, (extract(epoch from created_at) * 1000000)::bigint, relayed_at IS NOT NULL FROM outbox WHERE ` + pred +
		` AND topics && $6::text[] AND ` + posExpr + ` > ($2::bigint, $3::int, $4::bigint)
 ORDER BY coalesce(sync_id, 0), seq, created_at LIMIT $5`
	stateInitSQL = `INSERT INTO outbox_relay_state (relay_name, topics, last_relayed_ref) VALUES ($1, '{}', $2::jsonb) ON CONFLICT (relay_name) DO NOTHING`
	statePeekSQL = `SELECT last_relayed_ref FROM outbox_relay_state WHERE relay_name = $1`
	stateLockSQL = statePeekSQL + ` FOR UPDATE`
	stateDueSQL  = `SELECT relay_name FROM outbox_relay_state WHERE relay_name LIKE 'catchup:%' AND coalesce((last_relayed_ref->>'due')::boolean, false)
 AND coalesce((last_relayed_ref->>'next_at')::bigint, 0) <= $1 AND (coalesce(last_relayed_ref->>'token', '') = '' OR coalesce((last_relayed_ref->>'until')::bigint, 0) <= $1)
 ORDER BY coalesce((last_relayed_ref->>'last')::bigint, 0), relay_name LIMIT $2`
	recheckSQL = `SELECT id, created_at, type, coalesce(sync_id, 0), seq, (extract(epoch from created_at) * 1000000)::bigint, relayed_at IS NOT NULL FROM outbox WHERE ` + pred +
		` AND topics && $2::text[] AND ` + posExpr + ` IN (SELECT * FROM unnest($3::bigint[], $4::bigint[], $5::bigint[]))`
	stateSetSQL = `UPDATE outbox_relay_state SET last_relayed_ref = $2::jsonb WHERE relay_name = $1`
)

// cfail is failure for an error that may be nil.
func cfail(op string, err error) error {
	if err == nil {
		return nil
	}
	return failure(op, err)
}

var errLeaseLost = errors.New("events: catch-up lease was taken over")

type pgCatchStore struct {
	db        db.DB
	placement *tenancy.Placement
}

func (p pgCatchStore) tx(ctx context.Context, ro bool, fn func(context.Context, db.Tx) error) error {
	return p.db.WithTx(ctx, db.TxOptions{System: true, ReadOnly: ro, Placement: p.placement}, fn)
}

func (p pgCatchStore) peek(ctx context.Context, k catchKey) (st catchState, found bool, err error) {
	var raw []byte
	err = p.tx(ctx, true, func(ctx context.Context, tx db.Tx) error { return sqlRow(ctx, tx, statePeekSQL, k.name()).Scan(&raw) })
	if errors.Is(err, pgx.ErrNoRows) {
		return catchState{}, false, nil
	}
	if err != nil {
		return st, false, cfail("catch-up state", err)
	}
	return st, true, cfail("catch-up state", json.Unmarshal(raw, &st))
}

func (p pgCatchStore) start(ctx context.Context, k catchKey) error {
	raw, _ := json.Marshal(bootState())
	return cfail("catch-up state", p.tx(ctx, false, func(ctx context.Context, tx db.Tx) error {
		_, err := sqlExec(ctx, tx, stateInitSQL, k.name(), raw)
		return err
	}))
}

// locked reads the stream's row under FOR UPDATE, calls fn on it, and writes what fn returns when it asks for a write.
func (p pgCatchStore) locked(ctx context.Context, k catchKey, boot bool, fn func(catchState) (catchState, bool)) error {
	return cfail("catch-up state", p.tx(ctx, false, func(ctx context.Context, tx db.Tx) error {
		if boot {
			raw, _ := json.Marshal(bootState())
			if _, err := sqlExec(ctx, tx, stateInitSQL, k.name(), raw); err != nil {
				return err
			}
		}
		var raw []byte
		var st catchState
		if err := sqlRow(ctx, tx, stateLockSQL, k.name()).Scan(&raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &st); err != nil {
			return err
		}
		next, write := fn(st)
		if !write {
			return nil
		}
		raw, _ = json.Marshal(next)
		_, err := sqlExec(ctx, tx, stateSetSQL, k.name(), raw)
		return err
	}))
}

func (p pgCatchStore) lease(ctx context.Context, k catchKey, token string, now time.Time, gated bool) (got catchState, res leaseResult, err error) {
	err = p.locked(ctx, k, true, func(st catchState) (catchState, bool) {
		got, res = st.acquire(now, token, gated)
		return got, res != leaseBackoff
	})
	return got, res, err
}

func (p pgCatchStore) save(ctx context.Context, k catchKey, token string, now time.Time, from catchState) (ok bool, err error) {
	err = p.locked(ctx, k, false, func(st catchState) (catchState, bool) {
		var next catchState
		next, ok = st.progress(token, now, from)
		return next, ok
	})
	return ok, err
}

func (p pgCatchStore) finish(ctx context.Context, k catchKey, token string, now time.Time, reruns int, end func(catchState, bool) catchState) (again bool, err error) {
	ok := false
	err = p.locked(ctx, k, false, func(st catchState) (next catchState, write bool) {
		next, again, ok = st.finish(token, now, reruns, end)
		return next, ok
	})
	if err == nil && !ok {
		err = errLeaseLost
	}
	return again, err
}

func (p pgCatchStore) recheck(ctx context.Context, k catchKey, ps []Position) (out []outbound, err error) {
	sy, sq, mi := make([]int64, len(ps)), make([]int64, len(ps)), make([]int64, len(ps))
	for i, q := range ps {
		sy[i], sq[i], mi[i] = q.SyncID, int64(q.Seq), q.Micros
	}
	err = p.tx(ctx, true, func(ctx context.Context, tx db.Tx) error {
		out = nil
		return sqlRows(ctx, tx, recheckSQL, []any{nilUUID(k.ws), topicsOf(k.queue), sy, sq, mi}, func(rows pgx.Rows) error { return scanOutbound(rows, &out) })
	})
	return out, cfail("catch-up recheck", err)
}

func scanOutbound(rows pgx.Rows, out *[]outbound) error {
	var c outbound
	if e := rows.Scan(&c.id, &c.created, &c.typ, &c.pos.SyncID, &c.pos.Seq, &c.pos.Micros, &c.relayed); e != nil {
		return e
	}
	*out = append(*out, c)
	return nil
}

func (p pgCatchStore) page(ctx context.Context, k catchKey, from Position, limit int) (out []outbound, err error) {
	err = p.tx(ctx, true, func(ctx context.Context, tx db.Tx) error {
		out = nil
		return sqlRows(ctx, tx, catchupSQL, []any{nilUUID(k.ws), from.SyncID, from.Seq, from.Micros, limit, topicsOf(k.queue)}, func(rows pgx.Rows) error { return scanOutbound(rows, &out) })
	})
	return out, cfail("catch-up read", err)
}

func (p pgCatchStore) due(ctx context.Context, now time.Time, limit int) (out []catchKey, err error) {
	err = p.tx(ctx, true, func(ctx context.Context, tx db.Tx) error {
		out = nil
		return sqlRows(ctx, tx, stateDueSQL, []any{now.UnixMicro(), limit}, func(rows pgx.Rows) error {
			var name string
			if e := rows.Scan(&name); e != nil {
				return e
			}
			if k, ok := parseCatchName(name); ok {
				out = append(out, k)
			}
			return nil
		})
	})
	return out, cfail("catch-up due", err)
}
