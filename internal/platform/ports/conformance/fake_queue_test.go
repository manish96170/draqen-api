package conformance

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// fakeQueue is an in-memory reference queue with a manual clock. brk names one deliberate defect, so the mutation tests can show that
// the suite notices it.
type fakeQueue struct {
	mu    sync.Mutex
	now   time.Time
	rows  []*fqRow
	brk   string
	lease time.Duration
	max   int
	next  int
}

type fqRow struct {
	m       queue.Message
	id      string
	seq     int
	state   string // queued, running, done, dead
	attempt int
	runAt   time.Time
	until   time.Time
	token   int
}

var errFqLease = errors.New("fake queue: claim lost")

func newFakeQueue(brk string) *fakeQueue {
	return &fakeQueue{now: t0, brk: brk, lease: 5 * time.Minute, max: 3}
}

func (f *fakeQueue) Publish(_ context.Context, msgs ...queue.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, m := range msgs {
		if f.brk != "accepts invalid" && (m.Queue == "" || m.Kind == "" || m.Delay < 0) {
			return fmt.Errorf("%w: fake", queue.ErrBadMessage)
		}
		if m.DedupeKey != "" && f.brk != "ignores dedupe" && f.dup(m) {
			continue
		}
		run := f.now.Add(m.Delay)
		if f.brk == "ignores delay" {
			run = f.now
		}
		f.next++
		f.rows = append(f.rows, &fqRow{m: m, id: fmt.Sprint("m", f.next), seq: f.next, state: "queued", runAt: run})
	}
	return nil
}

func (f *fakeQueue) dup(m queue.Message) bool {
	for _, r := range f.rows {
		same := r.m.Queue == m.Queue && r.m.WorkspaceID == m.WorkspaceID && r.m.DedupeKey == m.DedupeKey
		if f.brk == "dedupe across workspaces" {
			same = r.m.Queue == m.Queue && r.m.DedupeKey == m.DedupeKey
		}
		if same && (r.state == "queued" || r.state == "running") {
			return true
		}
	}
	return false
}

func (f *fakeQueue) Subscribe(ctx context.Context, name string, h queue.Handler, o queue.SubOpts) error {
	if name == "" || h == nil {
		return fmt.Errorf("%w: fake", queue.ErrBadMessage)
	}
	var wg sync.WaitGroup
	for i := 0; i < max(1, o.Concurrency); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				if d, ok := f.claim(name); ok {
					f.handle(ctx, h, d)
				} else {
					time.Sleep(2 * time.Millisecond)
				}
			}
		}()
	}
	wg.Wait()
	return nil
}

func (f *fakeQueue) blocked(r *fqRow) bool {
	if r.m.GroupKey == "" || f.brk == "ignores group" {
		return false
	}
	for _, o := range f.rows {
		if o != r && o.m.Queue == r.m.Queue && o.m.WorkspaceID == r.m.WorkspaceID && o.m.GroupKey == r.m.GroupKey &&
			(o.state == "running" || (o.state == "queued" && o.seq < r.seq && f.brk != "group order")) {
			return true
		}
	}
	return false
}

func (f *fakeQueue) claim(name string) (queue.Delivery, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.rows {
		r := f.rows[i]
		if f.brk == "group order" {
			r = f.rows[len(f.rows)-1-i]
		}
		if r.state != "queued" || r.m.Queue != name || r.runAt.After(f.now) || f.blocked(r) {
			continue
		}
		r.state, r.attempt, r.until = "running", r.attempt+1, f.now.Add(f.lease)
		r.token++
		tok := r.token
		d := queue.Delivery{Message: r.m, ID: r.id, Attempt: r.attempt, ReceivedAt: f.now}
		d.Ack = func() error { return f.settle(r, tok, "ack", 0) }
		d.Nack = func(delay time.Duration) error { return f.settle(r, tok, "nack", delay) }
		d.Extend = func(x time.Duration) error { return f.extend(r, tok, x) }
		return d, true
	}
	return queue.Delivery{}, false
}
