package queue

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ByIDOutcome is what ops.claim_job_by_id answered. Only OutcomeClaimed carries a claim and a payload.
type ByIDOutcome string

const (
	OutcomeClaimed      ByIDOutcome = "claimed"
	OutcomeUnknown      ByIDOutcome = "unknown"       // no such job
	OutcomeCancelled    ByIDOutcome = "cancelled"     // canceled before it ran
	OutcomeFinished     ByIDOutcome = "finished"      // succeeded, failed or dead
	OutcomeLeased       ByIDOutcome = "leased"        // running under a live lease of another claim
	OutcomeNotDue       ByIDOutcome = "not_due"       // queued, run_at is still ahead
	OutcomeBusy         ByIDOutcome = "busy"          // locked by a concurrent transaction
	OutcomeGroupBlocked ByIDOutcome = "group_blocked" // its group is serialised behind another row
	OutcomeExhausted    ByIDOutcome = "exhausted"     // lease expired with every attempt used: the reaper moves it to dead
)

// ErrNotReady: the job exists and is not finished but cannot be claimed now (not due, busy, group blocked, attempts used up). The delivery is
// retried; it is not acked, so the job is not lost.
var ErrNotReady = errors.New("queue: the job cannot be claimed now")

// The system role calls the SECURITY DEFINER function: it finds the row by id alone, claims it like claimUpd does and returns the payload of the
// claimed row only. The workspace comes back from the row (r_workspace); nothing tenant-related is an argument.
const claimByIDSQL = `SELECT r_outcome, r_token, r_workspace, r_queue, r_kind, r_group, r_dedupe, r_attempts, r_max, r_backoff, r_request, r_chain, r_depth,
  r_by, r_prev_start, r_payload FROM ops.claim_job_by_id($1, $2, $3, $4)`

// claimByID claims one job by id. An error after the statement ran means the commit outcome is unknown: the row may be running under this
// token with nobody to run it, so it is released (fenced by the token; a no-op when the claim never committed), as claimOne does.
func (p *PG) claimByID(ctx context.Context, id uuid.UUID) (c claim, payload []byte, oc ByIDOutcome, err error) {
	now := p.clk.Now().UTC()
	err = p.db.WithTx(ctx, p.system(), func(ctx context.Context, tx db.Tx) error {
		var e error
		c, payload, oc, e = p.claimByIDTx(ctx, tx, id, now)
		return e
	})
	if err != nil {
		if c.token != "" {
			p.release(c)
		}
		return claim{}, nil, "", err
	}
	return c, payload, oc, nil
}

func (p *PG) claimByIDTx(ctx context.Context, tx db.Tx, id uuid.UUID, now time.Time) (c claim, payload []byte, oc ByIDOutcome, err error) {
	var (
		out                          string
		token, queue, kind           *string
		ws, chain, by                *uuid.UUID
		gk, ik, rid                  *string
		attempts, maxA, backS, depth *int
		prev                         *time.Time
	)
	err = rowSQL(ctx, tx, claimByIDSQL, id, p.cfg.WorkerID, now, now.Add(p.cfg.Lease)).
		Scan(&out, &token, &ws, &queue, &kind, &gk, &ik, &attempts, &maxA, &backS, &rid, &chain, &depth, &by, &prev, &payload)
	if err != nil {
		return claim{}, nil, "", fmt.Errorf("queue: claim by id: %w", err)
	}
	if oc = ByIDOutcome(out); oc != OutcomeClaimed {
		return claim{}, nil, oc, nil
	}
	if token == nil || kind == nil || queue == nil || attempts == nil || maxA == nil || backS == nil {
		return claim{}, nil, "", errors.New("queue: claim by id: an incomplete claim row")
	}
	c = claim{id: id, token: *token, ws: deref(ws), queue: *queue, kind: *kind, group: derefS(gk), dedupe: derefS(ik), attempts: *attempts, max: *maxA,
		prevStart: prev, backoff: time.Duration(*backS) * time.Second, trace: Trace{RequestID: derefS(rid), ChainID: deref(chain), RequestedBy: deref(by)}}
	if depth != nil {
		c.trace.ChainDepth = *depth
	}
	return c, payload, oc, nil
}
