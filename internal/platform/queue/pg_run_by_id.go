package queue

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// byIDSig is the signature the activation gate of RunByID looks for.
const byIDSig = "ops.claim_job_by_id(uuid, text, timestamptz, timestamptz)"

const byIDContractSQL = `SELECT coalesce((SELECT has_function_privilege(current_user, p.oid, 'EXECUTE') AND p.prosecdef FROM pg_proc p
  WHERE p.oid = to_regprocedure('` + byIDSig + `')), false)`

// admitByID is the activation gate of RunByID: the queue role contract (the system role cannot read a payload) and the claim-by-id function
// executable by the connected system role. A failure is never cached.
func (p *PG) admitByID(ctx context.Context) error {
	if err := p.admit(ctx); err != nil {
		return err
	}
	p.readyByID.mu.Lock()
	defer p.readyByID.mu.Unlock()
	if p.readyByID.ok {
		return nil
	}
	err := p.db.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true, Placement: p.cfg.Placement}, func(ctx context.Context, tx db.Tx) error {
		var ok bool
		if e := rowSQL(ctx, tx, byIDContractSQL).Scan(&ok); e != nil {
			return e
		}
		if !ok {
			return fmt.Errorf("%w: %s is missing, not SECURITY DEFINER or not executable by the system role", ErrRoleContract, byIDSig)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("queue: refusing to claim by id: %w", err)
	}
	p.readyByID.ok = true
	return nil
}

// RunByID claims the job id (the pointer of an SQS message) through ops.claim_job_by_id and runs h on it with the semantics of the Postgres
// claim: the per-claim token fences every later statement, Extend moves the lease, a nil result acks the row, Permanent(err) makes it dead, any
// other error re-queues it at once (the redelivery time is the queue's visibility timeout) or makes it dead when its attempts are used up.
//
// It returns nil when nothing is left to do for this delivery (the job ran and is settled, or it is unknown, canceled, finished or held by a
// live claim: a duplicate or late delivery runs nothing) and an error when the SQS message must come back: the handler failed and the job was
// re-queued, the job is not ready (ErrNotReady), the claim or the settling statement failed.
func (p *PG) RunByID(ctx context.Context, id uuid.UUID, h Handler) error {
	if id == uuid.Nil || h == nil {
		return fmt.Errorf("%w: a job id and a handler are required", ErrBadMessage)
	}
	if err := p.admitByID(ctx); err != nil {
		return err
	}
	c, payload, oc, err := p.claimByID(ctx, id)
	if err != nil {
		p.count(ctx, "queue_claim_errors_total", "")
		return err
	}
	switch oc {
	case OutcomeClaimed:
	case OutcomeUnknown, OutcomeCancelled, OutcomeFinished, OutcomeLeased:
		p.count(ctx, "queue_byid_skipped_total", "")
		return nil
	default:
		p.count(ctx, "queue_byid_not_ready_total", "")
		return fmt.Errorf("%w: %s", ErrNotReady, oc)
	}
	now := p.clk.Now().UTC()
	d := Delivery{ID: id.String(), Attempt: c.attempts, ReceivedAt: now, Message: Message{Queue: c.queue, Kind: c.kind, WorkspaceID: c.ws,
		Payload: payload, GroupKey: c.group, DedupeKey: c.dedupe, Meta: c.trace}}
	d.Ack, d.Nack, d.Extend = p.acker(ctx, d, c)
	if err := p.markStarted(ctx, d, c, now); err != nil {
		p.release(c)
		p.count(ctx, "queue_claim_errors_total", c.queue)
		return err
	}
	p.count(ctx, "queue_claimed_total", c.queue)
	return p.settle(ctx, p.run(ctx, h, d), d, c)
}

// markStarted stages job.started on the transaction of the claimed row's workspace (the row's, never the message's).
func (p *PG) markStarted(ctx context.Context, d Delivery, c claim, now time.Time) error {
	l := p.lifeOf(d, c, "started", "", now)
	return p.db.WithTx(p.lifeCtx(ctx, l), p.txFor(c), func(ctx context.Context, tx db.Tx) error { return p.lifeTx(ctx, tx, l) })
}

// settle writes the result of the handler to the claimed row, fenced by the token, and says whether the SQS message may be deleted.
func (p *PG) settle(ctx context.Context, herr error, d Delivery, c claim) error {
	switch {
	case herr == nil:
		return d.Ack()
	case IsPermanent(herr):
		return p.finish(ctx, d, c, "dead", 0, fmt.Sprintf("%T", herr))
	}
	if until, ok := DeferredUntil(herr); ok {
		ev, err := p.deferState(ctx, d, c, until, 0)
		switch {
		case err != nil:
			return err
		case ev == "failed":
			return herr // refused by the age bound and re-queued as a failure: the message comes back
		}
		return nil // deferred (the republisher sends a new pointer when it is due) or dead
	}
	ev, err := p.finishState(ctx, d, c, "nack", 0, fmt.Sprintf("%T", herr))
	switch {
	case err != nil:
		return err
	case ev == "dead":
		return nil // the attempts are used up: the row is dead and its DLQ event is staged
	}
	return herr
}
