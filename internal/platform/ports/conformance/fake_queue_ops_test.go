package conformance

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func (f *fakeQueue) handle(ctx context.Context, h queue.Handler, d queue.Delivery) {
	err := h(ctx, d)
	switch {
	case err == nil:
		if f.brk == "ack requeues" {
			_ = d.Nack(0)
			return
		}
		_ = d.Ack()
	case queue.IsPermanent(err) && f.brk != "permanent is retried":
		f.mu.Lock()
		for _, r := range f.rows {
			if r.id == d.ID && r.state == "running" {
				r.state = "dead"
			}
		}
		f.mu.Unlock()
	default:
		delay := queue.Backoff(30*time.Second, d.Attempt)
		if f.brk == "no backoff" {
			delay = 0
		}
		_ = d.Nack(delay)
	}
}

func (f *fakeQueue) settle(r *fqRow, tok int, mode string, delay time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.state != "running" || (r.token != tok && f.brk != "stale ack accepted") {
		return errFqLease
	}
	switch {
	case mode == "ack":
		r.state = "done"
	case r.attempt >= f.max && f.brk != "unbounded attempts":
		r.state = "dead"
	default:
		r.state, r.runAt = "queued", f.now.Add(delay)
	}
	return nil
}

func (f *fakeQueue) extend(r *fqRow, tok int, x time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.state != "running" || r.token != tok {
		return errFqLease
	}
	if f.brk != "extend ignored" {
		r.until = f.now.Add(x)
	}
	return nil
}

func (f *fakeQueue) advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	f.mu.Unlock()
}

func (f *fakeQueue) expire(_ context.Context, d time.Duration) error {
	f.advance(d)
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.rows {
		if r.state == "running" && r.until.Before(f.now) {
			r.state, r.runAt = "queued", f.now
		}
	}
	return nil
}

func (f *fakeQueue) dead(context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.rows {
		if r.state == "dead" {
			n++
		}
	}
	return n, nil
}

func (f *fakeQueue) subject() QueueSubject {
	return QueueSubject{Queue: f, Name: "q", Kind: "k", MaxAttempts: f.max, Ordered: true, Dedupe: true, Advance: f.advance,
		Lease: f.lease, Expire: f.expire, Dead: f.dead}
}
