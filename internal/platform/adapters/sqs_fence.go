package adapters

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events/eventqueue"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

var (
	// ErrFenceStale: a position at or below the recorded one (or the same position of another dedupe key). The message is dropped.
	ErrFenceStale = errors.New("adapters: stale position, not sent")
	// ErrFenceBusy: another sender holds the position of this (workspace, queue); the caller retries later.
	ErrFenceBusy = errors.New("adapters: another sender holds the fence")
	// ErrLeaseLost: the fence lease ended before the send finished, so the outcome is unknown; the caller republishes the same position.
	ErrLeaseLost = errors.New("adapters: fence lease lost during the send")
	// ErrUnfenced: Publish on a fenced queue would bypass the fence.
	ErrUnfenced = errors.New("adapters: use PublishFenced on a fenced queue")
)

// fenceStore is the conditional-write port next to SQS (for example a DynamoDB item per (workspace, queue)). Acquire atomically
// (1) rejects a position below the recorded one, or equal with another dedupe key, with ErrFenceStale, (2) rejects while another
// unexpired lease exists with ErrFenceBusy, (3) records the position and grants a lease that ends at Expires.
type fenceStore interface {
	Acquire(ctx context.Context, f eventqueue.Fence, ttl time.Duration) (fenceLease, error)
}

type fenceLease interface {
	Expires() time.Time
	Release(ctx context.Context) error
}

// FencedSQS is the eventqueue.FencedQueue over an SQS queue. SQS cannot make "check position" and "send" one atomic step, so the
// step is a lease: the position is recorded first, no other sender can pass while the lease runs, and the send is bounded to end
// Margin before the lease does. A sender that outlives its lease (send outcome unknown) reports ErrLeaseLost and the relay
// republishes the same position, which the store accepts again and the scoped FIFO dedupe id (5 min window) or the consumer inbox
// absorbs. Residual gap, stated plainly: if a send is delayed in the network beyond Margin after its context ended, the message can
// still land after a newer position; only the consumer inbox and idempotent handlers cover that.
type FencedSQS struct {
	q      queue.Queue
	store  fenceStore
	clk    clock.Clock
	ttl    time.Duration
	margin time.Duration
}

var _ eventqueue.FencedQueue = (*FencedSQS)(nil)

// NewFencedSQS wraps an SQS queue (queue.NewSQS). ttl is the lease length (default 30 s), margin the part of it kept back (default 5 s).
func NewFencedSQS(q queue.Queue, store fenceStore, clk clock.Clock, ttl, margin time.Duration) (*FencedSQS, error) {
	if q == nil || store == nil || clk == nil {
		return nil, fmt.Errorf("%w: queue, fence store and clock are required", queue.ErrBadMessage)
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	if margin <= 0 {
		margin = 5 * time.Second
	}
	if margin >= ttl {
		return nil, fmt.Errorf("%w: margin must be below the lease", queue.ErrBadMessage)
	}
	return &FencedSQS{q: q, store: store, clk: clk, ttl: ttl, margin: margin}, nil
}

func (*FencedSQS) Publish(context.Context, ...queue.Message) error { return ErrUnfenced }

func (*FencedSQS) Subscribe(context.Context, string, queue.Handler, queue.SubOpts) error {
	return queue.ErrUnsupported
}

// PublishFenced sends the messages one by one in order. A stale message is dropped and the rest continue; any other failure stops
// at once, so a later message never overtakes an earlier one.
func (f *FencedSQS) PublishFenced(ctx context.Context, fences []eventqueue.Fence, msgs ...queue.Message) error {
	if _, in := db.TxInfoFrom(ctx); in {
		return queue.ErrInTransaction
	}
	if len(fences) != len(msgs) {
		return fmt.Errorf("%w: %d fences for %d messages", queue.ErrBadMessage, len(fences), len(msgs))
	}
	for i, m := range msgs {
		if fences[i].Workspace != m.WorkspaceID || fences[i].Queue != m.Queue || fences[i].DedupeKey != m.DedupeKey {
			return fmt.Errorf("%w: fence %d does not describe its message", queue.ErrBadMessage, i)
		}
	}
	for i, m := range msgs {
		if err := f.one(ctx, fences[i], m); err != nil && !errors.Is(err, ErrFenceStale) {
			return err
		}
	}
	return nil
}

func (f *FencedSQS) one(ctx context.Context, fe eventqueue.Fence, m queue.Message) error {
	lease, err := f.store.Acquire(ctx, fe, f.ttl)
	if err != nil {
		return err
	}
	budget := lease.Expires().Sub(f.clk.Now()) - f.margin
	if budget <= 0 {
		return errors.Join(ErrLeaseLost, lease.Release(ctx))
	}
	sctx, cancel := context.WithTimeout(ctx, budget)
	err = f.q.Publish(sctx, m)
	cancel()
	if err == nil && !f.clk.Now().Before(lease.Expires()) {
		err = ErrLeaseLost
	}
	return errors.Join(err, lease.Release(ctx))
}
