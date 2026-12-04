package queue

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// The payload is the only thing the system role cannot read, so it is loaded where the tenant boundary is: a tenant row by draqen_app in
// a transaction with the workspace context (RLS ws_isolation applies), a system job through the SECURITY DEFINER function of the role
// contract. The tenant statement starts with the columns a tenant row owns so a failure injected there is a per-row failure.
const (
	loadSQL       = `SELECT workspace_id, kind, payload FROM jobs WHERE id = $1 AND locked_by = $2 AND state = 'running'`
	loadSystemSQL = `SELECT ops.system_job_payload($1, $2)`
	startSQL      = `UPDATE jobs SET attempts = greatest(attempts, $3::int), started_at = coalesce(started_at, $4::timestamptz)
	  WHERE id = $1 AND locked_by = $2 AND state = 'running'`
)

// rowError marks a failure of the payload read itself (as against the transaction, role or event machinery around it).
type rowError struct{ err error }

func (e rowError) Error() string { return "queue: load payload: " + e.err.Error() }
func (e rowError) Unwrap() error { return e.err }

func (p *PG) load(ctx context.Context, d Delivery, c claim, now time.Time) (payload []byte, err error) {
	ctx = p.lifeCtx(ctx, p.lifeOf(d, c, "started", "", now))
	err = p.db.WithTx(ctx, p.txFor(c), func(ctx context.Context, tx db.Tx) error {
		if c.ws == uuid.Nil {
			if e := rowSQL(ctx, tx, loadSystemSQL, c.id, c.token).Scan(&payload); e != nil {
				return rowError{e}
			}
			return p.start(ctx, tx, c, now)
		}
		var ws uuid.UUID
		var kind string
		if e := rowSQL(ctx, tx, loadSQL, c.id, c.token).Scan(&ws, &kind, &payload); e != nil {
			return rowError{e}
		}
		if e := p.start(ctx, tx, c, now); e != nil {
			return e
		}
		return p.lifeTx(ctx, tx, p.lifeOf(d, c, "started", "", now))
	})
	return payload, err
}

// start charges the attempt and stamps the first start in the payload-load transaction: it commits with the payload read and job.started,
// or not at all. Zero rows means the lease was lost meanwhile (not a failure of the row's payload).
func (p *PG) start(ctx context.Context, tx db.Tx, c claim, now time.Time) error {
	tag, err := execSQL(ctx, tx, startSQL, c.id, c.token, c.attempts, now)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrLeaseLost
	}
	return err
}

// loadFailed decides what a failed load costs. A failure of the payload read of this row (not infrastructure) is a failed attempt: the row
// goes back with the retry back-off and, after max_attempts, to dead with last_error = load_failed (the DLQ, visible to operators, with
// its event), so one poison row never starves the rest. Infrastructure and role failures condemn no row: the claim is released unchanged.
func (p *PG) loadFailed(ctx context.Context, d Delivery, c claim, err error) {
	var re rowError
	if !errors.As(err, &re) || isInfra(re.err) {
		p.release(c)
		return
	}
	p.count(ctx, "queue_poison_total", d.Queue)
	if e := p.finish(ctx, d, c, "nack", Backoff(c.backoff, c.attempts), "load_failed"); e != nil {
		p.count(ctx, "queue_claim_errors_total", d.Queue)
	}
}

// isInfra reports a failure that says nothing about the row: cancellation, a missing pool or placement, a connection or resource error,
// a privilege error (a role setup problem), a serialization retry.
func isInfra(err error) bool {
	var pg *pgconn.PgError
	var ne net.Error
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded), errors.Is(err, db.ErrNoSystemPool), errors.Is(err, db.ErrNoPlacement),
		errors.Is(err, tenancy.ErrTenantReadOnly), errors.Is(err, tenancy.ErrPlacementStale), errors.As(err, &ne), pgconn.SafeToRetry(err):
		return true
	case errors.As(err, &pg):
		c := pg.Code
		return len(c) >= 2 && (c[:2] == "08" || c[:2] == "53" || c[:2] == "57" || c[:2] == "40" || c == "42501" || c[:2] == "55")
	}
	return false
}

// release hands a claim back after an infrastructure failure: nothing ran, so the row returns to its state before the claim (attempts and
// started_at restored, whichever side of the start the lost outcome fell), fenced by the same token.
func (p *PG) release(c claim) {
	ctx, cancel := context.WithTimeout(context.Background(), ioTimeout)
	defer cancel()
	_ = p.db.WithTx(ctx, p.system(), func(ctx context.Context, tx db.Tx) error {
		_, err := execSQL(ctx, tx, `UPDATE jobs SET state = 'queued', attempts = least(attempts, $3::int), started_at = $4::timestamptz,
		  locked_by = NULL, locked_until = NULL WHERE id = $1 AND locked_by = $2 AND state = 'running'`, c.id, c.token, c.attempts-1, c.prevStart)
		return err
	})
}
