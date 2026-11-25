//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/events/eventqueue"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// F00-U13 review fixes (PR 46): each test failed on head 293fa8e before the fix.

func TestF46SweepContinuesPastBlockedFirstPage(t *testing.T) {
	e := startPG(t)
	a := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	b := uuid.MustParse("ffffffff-ffff-4fff-8fff-ffffffffffff")
	seed(t, e.admin, a, 1, 2, "events-rules")
	seed(t, e.admin, b, 1, 1, "events-rules")
	if _, err := e.admin.Exec(context.Background(), `UPDATE outbox SET next_attempt_at=now()+interval '1 hour' WHERE workspace_id=$1 AND sync_id=1`, a); err != nil {
		t.Fatal(err)
	}
	cfg := events.RelayConfig{DB: e.open(t), Publisher: &recPub{}, PerPass: 1}
	r, err := events.NewRelay(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := r.Sweep(context.Background(), 0); err != nil || n != 1 {
		t.Fatalf("relayed %d (err %v), want 1", n, err)
	}
}

// memFenced is a FencedQueue with the fence of Fence's contract: per (workspace, queue) it keeps the highest accepted position and accepts an equal
// one only for the same dedupe key. The check and the append are one step under the mutex.
type memFenced struct {
	first  atomic.Bool
	pid    chan int
	resume chan struct{}
	mu     sync.Mutex
	high   map[string]eventqueue.Fence
	got    []queue.Message
	seen   int
}

func (q *memFenced) Publish(context.Context, ...queue.Message) error {
	return errors.New("unfenced publish")
}
func (q *memFenced) Subscribe(context.Context, string, queue.Handler, queue.SubOpts) error {
	return nil
}

func less(a, b eventqueue.Fence) bool {
	if a.SyncID != b.SyncID {
		return a.SyncID < b.SyncID
	}
	if a.Seq != b.Seq {
		return a.Seq < b.Seq
	}
	return a.CreatedMicros < b.CreatedMicros
}

func (q *memFenced) PublishFenced(ctx context.Context, fences []eventqueue.Fence, msgs ...queue.Message) error {
	if q.pid != nil && q.first.CompareAndSwap(false, true) {
		ti, _ := db.TxInfoFrom(ctx)
		var pid int
		if err := ti.Q.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
			return err
		}
		q.pid <- pid
		<-q.resume
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, f := range fences {
		q.seen++
		k := f.Workspace.String() + "/" + f.Queue
		h, ok := q.high[k]
		if ok && (less(f, h) || !less(h, f) && f.DedupeKey != h.DedupeKey || f.DedupeKey == h.DedupeKey && !less(h, f)) {
			continue
		}
		q.high[k] = f
		q.got = append(q.got, msgs[i])
	}
	return nil
}

func newMemFenced() *memFenced { return &memFenced{high: map[string]eventqueue.Fence{}} }

// A relay whose connection is killed while a network send is in flight is overtaken (a transaction lock cannot fence it). Position and
// destination reach the transport through NewFencedPublisher, the stale resend is dropped, and an event with two topics (same position, two
// queues) is accepted once per queue.
func TestF46StalePublisherIsFencedByPosition(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 2, "events-rules", "events-index")
	q := newMemFenced()
	q.pid, q.resume = make(chan int, 1), make(chan struct{})
	p := eventqueue.NewFencedPublisher(q)
	r1, r2 := newRelay(t, e, p, nil), newRelay(t, e, p, nil)
	done := make(chan error, 1)
	go func() { _, err := r1.Sweep(context.Background(), 0); done <- err }()
	pid := <-q.pid
	if _, err := e.admin.Exec(context.Background(), "SELECT pg_terminate_backend($1, 5000)", pid); err != nil {
		close(q.resume)
		t.Fatal(err)
	}
	if n, err := r2.Sweep(context.Background(), 0); err != nil || n != 2 {
		close(q.resume)
		t.Fatalf("second relay: n=%d err=%v", n, err)
	}
	close(q.resume)
	<-done
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.seen < 8 || len(q.got) != 4 {
		t.Fatalf("seen %d accepted %d: want the stale resend dropped and one message per event and queue", q.seen, len(q.got))
	}
	last := map[string]string{}
	for _, m := range q.got {
		if last[m.Queue] == m.DedupeKey {
			t.Fatalf("a message was accepted twice: %s", m.DedupeKey)
		}
		last[m.Queue] = m.DedupeKey
	}
}

func TestF46RelayRefusesAnUnfencedPublisher(t *testing.T) {
	e := startPG(t)
	if _, err := events.NewRelay(events.RelayConfig{DB: e.open(t), Publisher: plainPub{}}); !errors.Is(err, events.ErrUnsafePublisher) {
		t.Fatalf("got %v", err)
	}
}

type plainPub struct{}

func (plainPub) Publish(context.Context, ...events.Dispatch) error { return nil }
