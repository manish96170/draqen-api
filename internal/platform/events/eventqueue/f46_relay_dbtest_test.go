//go:build dbtest

package eventqueue_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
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

// fencedPub is a transport with the fence the Dispatch contract demands: it accepts only a position greater than the last accepted one.
type fencedPub struct {
	first  atomic.Bool
	pid    chan int
	resume chan struct{}
	mu     sync.Mutex
	ids    []string
	last   map[uuid.UUID][2]int64
	seen   []events.Dispatch
}

func (p *fencedPub) Publish(ctx context.Context, msgs ...events.Dispatch) error {
	if p.first.CompareAndSwap(false, true) {
		ti, _ := db.TxInfoFrom(ctx)
		var pid int
		if err := ti.Q.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
			return err
		}
		p.pid <- pid
		<-p.resume
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range msgs {
		p.seen = append(p.seen, m)
		l := p.last[m.Workspace]
		if p.last != nil && (m.SyncID < l[0] || m.SyncID == l[0] && int64(m.Seq) <= l[1]) {
			continue
		}
		p.last[m.Workspace] = [2]int64{m.SyncID, int64(m.Seq)}
		p.ids = append(p.ids, m.DedupeKey[:36])
	}
	return nil
}

// A relay whose connection is killed while a network send is in flight is overtaken (a transaction lock cannot fence it); the messages carry
// (SyncID, Seq) so the transport drops the stale resend, and the order the transport accepts stays A, B.
func TestF46StalePublisherIsFencedByPosition(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 2, "events-rules")
	p := &fencedPub{pid: make(chan int, 1), resume: make(chan struct{}), last: map[uuid.UUID][2]int64{}}
	r1, r2 := newRelay(t, e, p, nil), newRelay(t, e, p, nil)
	done := make(chan error, 1)
	go func() { _, err := r1.Sweep(context.Background(), 0); done <- err }()
	pid := <-p.pid
	if _, err := e.admin.Exec(context.Background(), "SELECT pg_terminate_backend($1, 5000)", pid); err != nil {
		close(p.resume)
		t.Fatal(err)
	}
	if n, err := r2.Sweep(context.Background(), 0); err != nil || n != 2 {
		close(p.resume)
		t.Fatalf("second relay: n=%d err=%v", n, err)
	}
	close(p.resume)
	<-done
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.seen) != 4 || p.seen[0].SyncID != 1 || p.seen[1].SyncID != 2 || len(p.ids) != 2 || p.ids[0] == p.ids[1] {
		t.Fatalf("seen %d accepted %v: stale resend not fenced or position missing", len(p.seen), p.ids)
	}
}
