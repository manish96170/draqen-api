package events

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// A scope is one workspace (relayed as draqen_app under its context) or the instance events with workspace_id NULL (relayed as the system role).
// The relay reads metadata columns only, never the envelope (RelayContract), and publishes a reference the consumer resolves.
const (
	// one constant predicate for both scopes ($1 NULL = the instance rows); with a bound $1 the planner folds the other branch away
	pred = "(workspace_id = $1 OR ($1::uuid IS NULL AND workspace_id IS NULL))"

	lockSQL = `SELECT pg_try_advisory_xact_lock(hashtextextended('outbox-relay:' || coalesce($1::text, 'system'), 0))`
	loadSQL = `SELECT id, created_at, type, ordering_key, topics, attempts,
 (next_attempt_at IS NULL OR next_attempt_at <= now()) AND created_at <= now() - make_interval(secs => $3::float8)
 FROM outbox WHERE ` + pred + ` AND relayed_at IS NULL ORDER BY sync_id, seq, created_at LIMIT $2`
	markSQL = `UPDATE outbox SET relayed_at = now() WHERE ` + pred + ` AND relayed_at IS NULL AND (id, created_at) IN (SELECT * FROM unnest($2::uuid[], $3::timestamptz[]))`
	failSQL = `UPDATE outbox SET attempts = least(attempts, 32000) + 1,
 next_attempt_at = now() + make_interval(secs => least($4::float8, power(2, least(attempts, 20)) * $5::float8)) WHERE ` + pred + ` AND id = $2 AND created_at = $3`
	claimSQL = `SELECT workspace_id FROM outbox WHERE relayed_at IS NULL AND workspace_id > $1 GROUP BY workspace_id
 HAVING bool_or(next_attempt_at IS NULL OR next_attempt_at <= now()) ORDER BY workspace_id LIMIT $2`
	pausedSQL = `SELECT coalesce((SELECT paused FROM outbox_relay_state WHERE relay_name = $1), false)`
)

func lockArg(ws uuid.UUID) any {
	if ws == uuid.Nil {
		return nil
	}
	return ws.String()
}

func nilUUID(u uuid.UUID) any {
	if u == uuid.Nil {
		return nil
	}
	return u
}

type outRow struct {
	id      uuid.UUID
	created time.Time
	typ     string
	order   string
	topics  []string
	attempt int16
	ready   bool
}

func (r *PGRelay) txOpts(ws uuid.UUID) db.TxOptions {
	if ws == uuid.Nil {
		return db.TxOptions{System: true, Placement: r.cfg.Placement}
	}
	return db.TxOptions{Workspace: ws, Placement: r.cfg.Placement}
}

// pass relays the instance rows, then up to PerPass workspaces. A workspace that fails does not stop the others; every error is returned.
func (r *PGRelay) pass(ctx context.Context, older time.Duration) (int, error) {
	wss, paused, err := r.claim(ctx)
	if err != nil || paused {
		return 0, err
	}
	total, errs := 0, []error(nil)
	for _, ws := range append([]uuid.UUID{uuid.Nil}, wss...) {
		n, err := r.relayScope(ctx, ws, older)
		total += n
		errs = append(errs, err)
	}
	return total, errors.Join(errs...)
}

// claim reads workspace ids only (system role, R2-O7), round robin after the cursor.
func (r *PGRelay) claim(ctx context.Context) (wss []uuid.UUID, paused bool, err error) {
	r.mu.Lock()
	after := r.cursor
	r.mu.Unlock()
	err = r.cfg.DB.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true, Placement: r.cfg.Placement}, func(ctx context.Context, tx db.Tx) error {
		wss = nil
		if e := sqlRow(ctx, tx, pausedSQL, r.cfg.Name).Scan(&paused); e != nil || paused {
			return e
		}
		return sqlRows(ctx, tx, claimSQL, []any{after, r.cfg.PerPass}, func(rows pgx.Rows) error {
			var ws uuid.UUID
			if e := rows.Scan(&ws); e != nil {
				return e
			}
			wss = append(wss, ws)
			return nil
		})
	})
	if err != nil {
		return nil, false, failure("claim", err)
	}
	r.mu.Lock()
	r.cursor = uuid.Nil
	if len(wss) == r.cfg.PerPass {
		r.cursor = wss[len(wss)-1]
	}
	r.mu.Unlock()
	return wss, paused, nil
}

func (r *PGRelay) load(ctx context.Context, tx db.Tx, ws uuid.UUID, older time.Duration) (out []outRow, err error) {
	err = sqlRows(ctx, tx, loadSQL, []any{nilUUID(ws), r.cfg.Batch, older.Seconds()}, func(rows pgx.Rows) error {
		var o outRow
		if e := rows.Scan(&o.id, &o.created, &o.typ, &o.order, &o.topics, &o.attempt, &o.ready); e != nil {
			return e
		}
		if !o.ready { // order is per workspace: a row in back-off, or too young for a sweep, holds back everything after it
			return errStop
		}
		out = append(out, o)
		return nil
	})
	if errors.Is(err, errStop) {
		err = nil
	}
	return out, err
}

var errStop = errors.New("stop")

func (r *PGRelay) relayScope(ctx context.Context, ws uuid.UUID, older time.Duration) (n int, err error) {
	var failed *outRow
	err = r.cfg.DB.WithTx(ctx, r.txOpts(ws), func(ctx context.Context, tx db.Tx) error {
		n, failed = 0, nil
		var got bool
		if e := sqlRow(ctx, tx, lockSQL, lockArg(ws)).Scan(&got); e != nil || !got {
			return e
		}
		rows, e := r.load(ctx, tx, ws, older)
		if e != nil || len(rows) == 0 {
			return e
		}
		for i := range rows {
			if e := r.publish(ctx, ws, rows[i]); e != nil {
				failed = &rows[i]
				return e
			}
		}
		if e := r.mark(ctx, tx, ws, rows); e != nil {
			return e
		}
		n = len(rows)
		return nil
	})
	if err != nil {
		if failed != nil {
			r.fail(ctx, ws, *failed)
		}
		return 0, failure("relay", err)
	}
	return n, nil
}
