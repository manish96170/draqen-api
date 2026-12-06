package events

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

// ModeFencedPG: the relay itself holds the position fence in Postgres (outbox_relay_state, see relay_fence_pg.go) and the transport reports an
// acknowledgment per message (AckPublisher). The send happens between two system transactions and outside any of them; the second one marks the
// acknowledged rows and moves the fence only for the holder that still owns it. A message the transport does not acknowledge, including one whose
// outcome is unknown, is sent again with the same dedupe id (idempotent inside the five-minute FIFO window; later a duplicate is absorbed by the
// consumer inbox, which dedupes by event id). No strict order is claimed across a lease loss.
const ModeFencedPG = "fenced-pg"

// AckPublisher is the transport of ModeFencedPG. PublishAcked returns one bool per message in order: true only when the transport accepted it. A
// false entry may still have been accepted (unknown outcome). The Publish method of Publisher is not used by this mode.
type AckPublisher interface {
	ModePublisher
	PublishAcked(ctx context.Context, msgs ...Dispatch) ([]bool, error)
}

var errAckShape = errors.New("events: transport returned a malformed acknowledgment")

// relayFenced relays one scope: claim (fence take and load, one transaction), send, then acknowledge (marks and positions, one transaction). The
// relay does not advance past position N until the send of N is acknowledged: only the acknowledged prefix of the rows is marked and fenced, the
// first unacknowledged row is recorded as failed (attempts, back-off) and everything after it waits, even when its own send succeeded (it will be
// sent again and deduped).
func (r *PGRelay) relayFenced(ctx context.Context, ws uuid.UUID, older time.Duration) (int, error) {
	var c *fenceClaim
	token := ids.New().String()
	err := r.cfg.DB.WithTx(ctx, r.txOpts(ws), func(ctx context.Context, tx db.Tx) error {
		c = nil
		cl, busy, e := r.takeFence(ctx, tx, ws, token)
		if e != nil || busy {
			return e
		}
		if cl.rows, e = r.load(ctx, tx, ws, older); e != nil || len(cl.rows) == 0 {
			return e
		}
		if e = r.writeTake(ctx, tx, cl); e == nil {
			c = cl
		}
		return e
	})
	if err != nil {
		return 0, failure("relay", err)
	}
	if c == nil {
		return 0, nil
	}
	s := r.sendClaimed(ctx, ws, c)
	n, err := r.settle(ctx, ws, c, s)
	if err != nil {
		if errors.Is(err, ErrFenced) {
			r.count(ctx, "relay_fenced_total", 1)
		}
		return n, failure("relay", err)
	}
	if s.err != nil {
		return n, failure("relay", s.err)
	}
	return n, nil
}

// settle is the acknowledging transaction. Its marks and positions commit together, or not at all when the fence was taken meanwhile.
func (r *PGRelay) settle(ctx context.Context, ws uuid.UUID, c *fenceClaim, s sendResult) (int, error) {
	acked := c.rows[:s.acked]
	err := r.cfg.DB.WithTx(ctx, r.txOpts(ws), func(ctx context.Context, tx db.Tx) error {
		if e := r.settleFence(ctx, tx, ws, c, acked, s.queues()); e != nil {
			return e
		}
		if len(acked) > 0 {
			if e := r.markAcked(ctx, tx, ws, acked); e != nil {
				return e
			}
		}
		if s.err != nil && s.acked < len(c.rows) {
			o := c.rows[s.acked]
			if _, e := sqlExec(ctx, tx, failSQL, nilUUID(ws), o.id, o.created, r.cfg.MaxBack.Seconds(), r.cfg.Backoff.Seconds()); e != nil {
				return failure("relay fail record", e)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(acked), nil
}

// checkMode returns the AckPublisher of a ModeFencedPG publisher, or ErrUnsafePublisher when the publisher states no accepted mode.
func checkMode(p Publisher) (AckPublisher, error) {
	mp, ok := p.(ModePublisher)
	if !ok {
		return nil, ErrUnsafePublisher
	}
	switch mp.DeliveryMode() {
	case ModeAtomic, ModeFenced, ModeDeduped:
		return nil, nil
	case ModeFencedPG:
		if ap, ok := p.(AckPublisher); ok {
			return ap, nil
		}
	}
	return nil, ErrUnsafePublisher
}

// markAcked marks the acknowledged rows. A row that is already marked means somebody else relayed it after this holder's lease ran out (a relay of
// another mode, the sweep or an operator): the holder is stale, so the settle fails closed with ErrFenced and changes nothing.
func (r *PGRelay) markAcked(ctx context.Context, tx db.Tx, ws uuid.UUID, rows []outRow) error {
	ids, ats := make([]uuid.UUID, len(rows)), make([]time.Time, len(rows))
	for i, o := range rows {
		ids[i], ats[i] = o.id, o.created
	}
	n, err := sqlExec(ctx, tx, markSQL, nilUUID(ws), ids, ats)
	if err != nil {
		return failure("relay mark", err)
	}
	if n != int64(len(rows)) {
		return ErrFenced
	}
	return nil
}
