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
const candSQL = `SELECT j.id, j.workspace_id, j.group_key, j.started_at FROM jobs j
  WHERE j.queue = $1 AND j.state = 'queued' AND j.run_at <= $2
    AND (j.workspace_id IS NULL OR NOT (j.workspace_id = ANY($3::uuid[])))
    AND ` + groupGate + `
  ORDER BY j.priority, j.run_at, j.id
  FOR UPDATE SKIP LOCKED LIMIT 1`

// The lock key is injective in (queue, workspace, group): length-prefixed text, an explicit marker for a NULL workspace. The 64-bit hash can
// still collide; a collision only makes two unrelated groups wait for each other's claim transaction (availability, never correctness).
const groupKeyExpr = `hashtextextended(
  length($1::text)::text || ':' || $1::text || ':' || coalesce('w' || $2::text, 'n') || ':' || length($3::text)::text || ':' || $3::text, 0)`

const groupLockSQL = `SELECT pg_advisory_xact_lock(` + groupKeyExpr + `)`

const recheckSQL = `SELECT 1 FROM jobs j WHERE j.id = $1 AND j.state = 'queued' AND ` + groupGate

// The claim charges no attempt and stamps no start: both happen in the payload-load transaction (startSQL), together with job.started,
// so a claim whose work never started (a lost commit, a failed hand-back) costs nothing when the lease expires. attempts is returned
// as the value the claim will have once started.
const claimUpd = `UPDATE jobs u SET state = 'running', locked_by = $3 || ':' || gen_random_uuid()::text, locked_until = $2
WHERE u.id = $1 AND u.state = 'queued'
RETURNING u.locked_by, u.workspace_id, u.kind, u.group_key, u.idempotency_key, u.attempts + 1, u.max_attempts, u.backoff_s, u.request_id,
  u.chain_id, u.chain_depth, u.requested_by_id`

// claim is what the system role learns about a claimed row: lifecycle columns and trace ids, never the payload.
type claim struct {
	id            uuid.UUID
	token         string
	ws            uuid.UUID
	kind          string
	group, dedupe string
	attempts, max int
	prevStart     *time.Time // started_at before the claim, restored by release
	backoff       time.Duration
	trace         Trace
}

// claimOne returns ok=false only when the statements ran and found nothing; every error (including a failed fairness read) is an error.
// An error after the claim statement ran means the commit outcome is unknown (a cancellation or deadline can land after the server
// committed): the row may be running under this token with its attempt charged and nobody to run it, so it is released, fenced by the
// token (a no-op when the claim never committed).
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
			if ok {
				p.release(c)
			}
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
	if e := rowSQL(ctx, tx, candSQL, queue, now, skip).Scan(&c.id, &ws, &gk, &c.prevStart); e != nil {
		if e == pgx.ErrNoRows {
			return claim{}, false, false, nil
		}
		return claim{}, false, false, e
	}
	if gk != nil {
		if _, e := execSQL(ctx, tx, groupLockSQL, queue, wsText(ws), *gk); e != nil {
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
	if e := p.markRunning(ctx, tx, &c, now); e != nil {
		return claim{}, false, false, e
	}
	return c, true, false, nil
}

func (p *PG) markRunning(ctx context.Context, tx db.Tx, c *claim, now time.Time) error {
	var (
		ws, chain, by *uuid.UUID
		gk, ik, rid   *string
		backS         int
		depth         *int16
	)
	err := rowSQL(ctx, tx, claimUpd, c.id, now.Add(p.cfg.Lease), p.cfg.WorkerID).
		Scan(&c.token, &ws, &c.kind, &gk, &ik, &c.attempts, &c.max, &backS, &rid, &chain, &depth, &by)
	if err != nil {
		return err
	}
	c.ws, c.group, c.dedupe, c.backoff = deref(ws), derefS(gk), derefS(ik), time.Duration(backS)*time.Second
	c.trace = Trace{RequestID: derefS(rid), ChainID: deref(chain), RequestedBy: deref(by)}
	if depth != nil {
		c.trace.ChainDepth = int(*depth)
	}
	return nil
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

func wsText(ws *uuid.UUID) *string {
	if ws == nil {
		return nil
	}
	s := ws.String()
	return &s
}
