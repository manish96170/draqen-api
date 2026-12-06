package events

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// A scope is one workspace or the instance events with workspace_id NULL. The system role loads and marks the rows of every scope (it has no SELECT
// on the envelope: RelayContract) and publishes a reference the consumer resolves. The tenant jobs of an atomic publisher are inserted by draqen_app
// under the workspace context in a transaction of their own (the system role may insert instance jobs only), see publishRows.
const (
	// one constant predicate for both scopes ($1 NULL = the instance rows); with a bound $1 the planner folds the other branch away
	pred = "(workspace_id = $1 OR ($1::uuid IS NULL AND workspace_id IS NULL))"

	lockSQL = `SELECT pg_try_advisory_xact_lock(hashtextextended('outbox-relay:' || coalesce($1::text, 'system'), 0))`
	loadSQL = `SELECT id, created_at, type, ordering_key, topics, attempts, coalesce(sync_id, 0), seq,
 (next_attempt_at IS NULL OR next_attempt_at <= now()) AND created_at <= now() - make_interval(secs => $3::float8)
 FROM outbox WHERE ` + pred + ` AND relayed_at IS NULL ORDER BY sync_id, seq, created_at LIMIT $2`
	markSQL = `UPDATE outbox SET relayed_at = now() WHERE ` + pred + ` AND relayed_at IS NULL AND (id, created_at) IN (SELECT * FROM unnest($2::uuid[], $3::timestamptz[]))`
	failSQL = `UPDATE outbox SET attempts = least(attempts, 32000) + 1,
 next_attempt_at = now() + make_interval(secs => least($4::float8, power(2, least(attempts, 20)) * $5::float8)) WHERE ` + pred + ` AND id = $2 AND created_at = $3`
	claimSQL = `SELECT workspace_id FROM outbox WHERE relayed_at IS NULL AND workspace_id > $1 GROUP BY workspace_id
 HAVING bool_or(next_attempt_at IS NULL OR next_attempt_at <= now()) ORDER BY workspace_id LIMIT $2`
	markedSQL = `SELECT count(*) FROM outbox WHERE ` + pred + ` AND relayed_at IS NOT NULL AND (id, created_at) IN (SELECT * FROM unnest($2::uuid[], $3::timestamptz[]))`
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
	syncID  int64
	seq     int
	ready   bool
}

func (r *PGRelay) txOpts(uuid.UUID) db.TxOptions {
	return db.TxOptions{System: true, Placement: r.cfg.Placement}
}

// fenceSQL re-checks on the system transaction that it is alive and still holds the scope's advisory lock (a re-entrant try-lock returns true only for
// the holder). A lost connection fails it and so aborts the tenant transaction before its commit.
const fenceSQL = `SELECT pg_try_advisory_xact_lock(hashtextextended('outbox-relay:' || coalesce($1::text, 'system'), 0)) /* relay-fence */`

// publishRows publishes the rows in order. The dedupe mode inserts the tenant jobs as draqen_app under the workspace context in a transaction of its own,
// fenced on the system transaction before it commits and committed before the mark: a failure after the fence republishes them, and the dedupe key makes
// that a no-op while they are queued; the next relay restarts from the oldest unrelayed position, so order is restored (RULE-11). Instance rows and the
// other modes publish inside the system transaction.
func (r *PGRelay) publishRows(ctx context.Context, tx db.Tx, ws uuid.UUID, rows []outRow) (failed *outRow, err error) {
	each := func(ctx context.Context) error {
		for i := range rows {
			if err := r.publish(ctx, ws, rows[i]); err != nil {
				failed = &rows[i]
				return err
			}
		}
		return nil
	}
	if mp, ok := r.cfg.Publisher.(ModePublisher); ws == uuid.Nil || !ok || mp.DeliveryMode() != ModeDeduped {
		return failed, each(ctx)
	}
	err = r.cfg.DB.WithTx(ctx, db.TxOptions{Workspace: ws, Placement: r.cfg.Placement}, func(tctx context.Context, _ db.Tx) error {
		failed = nil
		if e := each(tctx); e != nil {
			return e
		}
		var held bool
		if e := sqlRow(ctx, tx, fenceSQL, lockArg(ws)).Scan(&held); e != nil || !held {
			if e == nil {
				e = errors.New("relay lock no longer held")
			}
			return e
		}
		return nil
	})
	return failed, err
}

func (r *PGRelay) load(ctx context.Context, tx db.Tx, ws uuid.UUID, older time.Duration) (out []outRow, err error) {
	err = sqlRows(ctx, tx, loadSQL, []any{nilUUID(ws), r.cfg.Batch, older.Seconds()}, func(rows pgx.Rows) error {
		var o outRow
		if e := rows.Scan(&o.id, &o.created, &o.typ, &o.order, &o.topics, &o.attempt, &o.syncID, &o.seq, &o.ready); e != nil {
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
	if r.ack != nil {
		return r.relayFenced(ctx, ws, older)
	}
	var failed *outRow
	err = r.cfg.DB.WithTx(ctx, r.txOpts(ws), func(ctx context.Context, tx db.Tx) error {
		n, failed = 0, nil
		var got bool
		if e := sqlRow(ctx, tx, lockSQL, lockArg(ws)).Scan(&got); e != nil || !got {
			return e
		}
		if live, e := fenceLive(ctx, tx, ws); e != nil || live { // a fenced relay (ModeFencedPG) holds this scope: its rows are not ours to send or mark
			return e
		}
		rows, e := r.load(ctx, tx, ws, older)
		if e != nil || len(rows) == 0 {
			return e
		}
		var f *outRow
		if f, e = r.publishRows(ctx, tx, ws, rows); e != nil {
			failed = f
			return e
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
