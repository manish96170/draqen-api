package queue

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// claimSQL is the whole claim: candidate choice, state check and transition in one statement (RULE-22), so there is no read-then-update
// gap. It returns ids and the fresh per-claim token only (R2-O7); the payload is loaded separately by (id, token).
const claimSQL = `WITH cand AS (
  SELECT j.id FROM jobs j
  WHERE j.queue = $1 AND j.state = 'queued' AND j.run_at <= $2
    AND (j.workspace_id IS NULL OR NOT (j.workspace_id = ANY($5::uuid[])))
    AND ` + groupGate + `
  ORDER BY j.priority, j.run_at, j.id
  FOR UPDATE SKIP LOCKED LIMIT 1)
UPDATE jobs u SET state = 'running', attempts = u.attempts + 1, locked_by = $4 || ':' || gen_random_uuid()::text,
  locked_until = $3, heartbeat_at = $2, started_at = coalesce(u.started_at, $2)
FROM cand WHERE u.id = cand.id AND u.state = 'queued'
RETURNING u.id, u.locked_by`

const loadSQL = `SELECT workspace_id, kind, payload, group_key, idempotency_key, attempts, max_attempts, backoff_s,
  request_id, chain_id, chain_depth, requested_by_id FROM jobs WHERE id = $1 AND locked_by = $2 AND state = 'running'`

type claim struct {
	id    uuid.UUID
	token string
}

// claimOne returns ok=false only when the statement ran and found nothing; every error (including a failed fairness read) is an error.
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
	now := p.clk.Now().UTC()
	err = p.db.WithTx(ctx, p.system(), func(ctx context.Context, tx db.Tx) error {
		ok = false
		e := rowSQL(ctx, tx, claimSQL, queue, now, now.Add(p.cfg.Lease), p.cfg.WorkerID, skip).Scan(&c.id, &c.token)
		if e == pgx.ErrNoRows {
			return nil
		}
		ok = e == nil
		return e
	})
	if err != nil {
		return claim{}, false, err
	}
	return c, ok, nil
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
