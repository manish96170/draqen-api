package queue

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// The claim is two statements in one transaction. candSQL picks the candidate (SKIP LOCKED, group gate); for a grouped row the
// transaction then takes the advisory lock of its (queue, workspace, group) and re-checks the gate in a fresh statement before claimUpd
// moves it to running. The lock is held until the claim commits, so a second claimer of the group waits, then sees the running row and
// the gate refuses (review B01: a single-statement gate could not see an uncommitted claim or an uncommitted earlier enqueue).
const candSQL = `SELECT j.id, j.workspace_id, j.group_key FROM jobs j
  WHERE j.queue = $1 AND j.state = 'queued' AND j.run_at <= $2
    AND (j.workspace_id IS NULL OR NOT (j.workspace_id = ANY($3::uuid[])))
    AND ` + groupGate + `
  ORDER BY j.priority, j.run_at, j.id
  FOR UPDATE SKIP LOCKED LIMIT 1`

const groupLockSQL = `SELECT pg_advisory_xact_lock(hashtextextended($1::text || chr(31) || $2::text || chr(31) || $3::text, 0))`

const recheckSQL = `SELECT 1 FROM jobs j WHERE j.id = $1 AND j.state = 'queued' AND ` + groupGate

const claimUpd = `UPDATE jobs u SET state = 'running', attempts = u.attempts + 1, locked_by = $4 || ':' || gen_random_uuid()::text,
  locked_until = $3, heartbeat_at = $2, started_at = coalesce(u.started_at, $2)
WHERE u.id = $1 AND u.state = 'queued'
RETURNING u.locked_by`

const loadSQL = `SELECT workspace_id, kind, payload, group_key, idempotency_key, attempts, max_attempts, backoff_s,
  request_id, chain_id, chain_depth, requested_by_id FROM jobs WHERE id = $1 AND locked_by = $2 AND state = 'running'`

type claim struct {
	id    uuid.UUID
	token string
}

// claimOne returns ok=false only when the statements ran and found nothing; every error (including a failed fairness read) is an error.
func (p *PG) claimOne(ctx context.Context, queue string) (c claim, ok bool, err error) {
	skip := []uuid.UUID{}
	if p.cfg.Skip != nil {
		if skip, err = p.cfg.Skip(ctx, queue); err != nil {
			return c, false, fmt.Errorf("queue: fairness read: %w", err)
		}
		if skip == nil {
			skip = []uuid.UUID{}
		}
	}
	for try := 0; try < claimTries; try++ {
		now := p.clk.Now().UTC()
		var retry bool
		err = p.db.WithTx(ctx, p.system(), func(ctx context.Context, tx db.Tx) error {
			var e error
			c, ok, retry, e = p.claimTx(ctx, tx, queue, now, skip)
			return e
		})
		if err != nil {
			return claim{}, false, err
		}
		if !retry {
			return c, ok, nil
		}
	}
	return claim{}, false, nil
}

// claimTries bounds the immediate retries after a grouped candidate lost its gate to a concurrent claim.
const claimTries = 4

// claimTx runs the claim inside tx. retry is true when the candidate was refused by the re-check under the group lock.
func (p *PG) claimTx(ctx context.Context, tx db.Tx, queue string, now time.Time, skip []uuid.UUID) (c claim, ok, retry bool, err error) {
	var (
		ws *uuid.UUID
		gk *string
	)
	if e := rowSQL(ctx, tx, candSQL, queue, now, skip).Scan(&c.id, &ws, &gk); e != nil {
		if e == pgx.ErrNoRows {
			return claim{}, false, false, nil
		}
		return claim{}, false, false, e
	}
	if gk != nil {
		if _, e := execSQL(ctx, tx, groupLockSQL, queue, deref(ws).String(), *gk); e != nil {
			return claim{}, false, false, e
		}
		var one int
		if e := rowSQL(ctx, tx, recheckSQL, c.id).Scan(&one); e != nil {
			if e == pgx.ErrNoRows {
				return claim{}, false, true, nil
			}
			return claim{}, false, false, e
		}
	}
	if e := rowSQL(ctx, tx, claimUpd, c.id, now, now.Add(p.cfg.Lease), p.cfg.WorkerID).Scan(&c.token); e != nil {
		return claim{}, false, false, e
	}
	return c, true, false, nil
}

// rowInfo is what the finish path needs from the claimed row.
type rowInfo struct {
	max     int
	backoff time.Duration
}

func (p *PG) load(ctx context.Context, queue string, c claim, now time.Time) (Delivery, rowInfo, error) {
	var (
		d                     Delivery
		ws, chain, by         *uuid.UUID
		gk, ik, rid           *string
		attempts, maxA, backS int
		depth                 *int16
	)
	d.Queue, d.ID, d.ReceivedAt = queue, c.id.String(), now
	err := p.db.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		return rowSQL(ctx, tx, loadSQL, c.id, c.token).Scan(&ws, &d.Kind, &d.Payload, &gk, &ik, &attempts, &maxA, &backS, &rid, &chain, &depth, &by)
	})
	if err != nil {
		return d, rowInfo{}, err
	}
	d.Attempt, d.WorkspaceID, d.GroupKey, d.DedupeKey = attempts, deref(ws), derefS(gk), derefS(ik)
	d.Meta = Trace{RequestID: derefS(rid), ChainID: deref(chain), RequestedBy: deref(by)}
	if depth != nil {
		d.Meta.ChainDepth = int(*depth)
	}
	ri := rowInfo{max: maxA, backoff: time.Duration(backS) * time.Second}
	d.Ack, d.Nack, d.Extend = p.acker(ctx, d, c, ri)
	return d, ri, nil
}

func deref(u *uuid.UUID) uuid.UUID {
	if u == nil {
		return uuid.Nil
	}
	return *u
}

func derefS(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
