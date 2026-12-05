package adapters

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events/eventqueue"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

var wsA = uuid.MustParse("00000000-0000-0000-0000-000000000001")

type sendAPI struct {
	sent   []string
	onSend func()
	err    error
}

func (a *sendAPI) SendBatch(_ context.Context, _ string, es []queue.BatchEntry) (queue.BatchResult, error) {
	if a.onSend != nil {
		a.onSend()
	}
	if a.err != nil {
		return queue.BatchResult{}, a.err
	}
	for _, e := range es {
		a.sent = append(a.sent, e.DedupeID)
	}
	return queue.BatchResult{}, nil
}

func fixture(t *testing.T) (*FencedSQS, *sendAPI, *clock.FakeClock, *MemFenceStore) {
	t.Helper()
	clk := clock.Fake(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	api := &sendAPI{}
	q := queue.NewSQS(api, map[string]string{"events": "https://sqs.example.test/1/events.fifo"}, clk)
	st := NewMemFenceStore(clk)
	f, err := NewFencedSQS(q, st, clk, 30*time.Second, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return f, api, clk, st
}

func at(sync int64, d string) (eventqueue.Fence, queue.Message) {
	return eventqueue.Fence{Workspace: wsA, Queue: "events", DedupeKey: d, SyncID: sync, Seq: 1, CreatedMicros: 1},
		queue.Message{Queue: "events", Kind: "event.dispatch", WorkspaceID: wsA, GroupKey: "g", DedupeKey: d}
}

func TestFencedStaleSendIsDropped(t *testing.T) {
	f, api, _, _ := fixture(t)
	f5, m5 := at(5, "d5")
	f6, m6 := at(6, "d6")
	if err := f.PublishFenced(context.Background(), []eventqueue.Fence{f6}, m6); err != nil {
		t.Fatal(err)
	}
	// a stale resend (older position) and the same position with another dedupe key are dropped without a send, and without an error
	f6b, m6b := at(6, "other")
	if err := f.PublishFenced(context.Background(), []eventqueue.Fence{f5, f6b}, m5, m6b); err != nil || len(api.sent) != 1 {
		t.Fatalf("err %v sent %d", err, len(api.sent))
	}
	// the same position and dedupe key is accepted again (relay retry after a lost mark)
	if err := f.PublishFenced(context.Background(), []eventqueue.Fence{f6}, m6); err != nil || len(api.sent) != 2 {
		t.Fatalf("retry: err %v sent %d", err, len(api.sent))
	}
}

func TestFencedLeaseLoss(t *testing.T) {
	f, api, clk, st := fixture(t)
	f5, m5 := at(5, "d5")
	f6, m6 := at(6, "d6")
	api.onSend = func() { clk.Advance(31 * time.Second) } // the send outlives the lease
	err := f.PublishFenced(context.Background(), []eventqueue.Fence{f5}, m5)
	if !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("slow send: %v", err)
	}
	api.onSend = nil
	if err := f.PublishFenced(context.Background(), []eventqueue.Fence{f6}, m6); err != nil { // a newer sender takes over the expired lease
		t.Fatal(err)
	}
	n := len(api.sent)
	if err := f.PublishFenced(context.Background(), []eventqueue.Fence{f5}, m5); err != nil || len(api.sent) != n {
		t.Fatalf("the old sender's retry after a newer position must be dropped: %v %d", err, len(api.sent)-n)
	}
	// a lease already inside its margin is never used for a send
	n = len(api.sent)
	q := queue.NewSQS(api, map[string]string{"events": "u.fifo"}, clk)
	short, _ := NewFencedSQS(q, nearlyExpired{clk}, clk, 30*time.Second, 5*time.Second)
	f7, m7 := at(7, "d7")
	if err := short.PublishFenced(context.Background(), []eventqueue.Fence{f7}, m7); !errors.Is(err, ErrLeaseLost) || len(api.sent) != n {
		t.Fatalf("near-expired lease: %v", err)
	}
	_ = st
}

type nearlyExpired struct{ clk clock.Clock }

type shortLease struct{ exp time.Time }

func (l shortLease) Expires() time.Time            { return l.exp }
func (l shortLease) Release(context.Context) error { return nil }

func (n nearlyExpired) Acquire(context.Context, eventqueue.Fence, time.Duration) (fenceLease, error) {
	return shortLease{n.clk.Now().Add(time.Second)}, nil
}

func TestFencedBusyAndFailureStops(t *testing.T) {
	f, api, _, st := fixture(t)
	f5, m5 := at(5, "d5")
	f6, m6 := at(6, "d6")
	if _, err := st.Acquire(context.Background(), f5, time.Minute); err != nil { // another sender holds the fence
		t.Fatal(err)
	}
	if err := f.PublishFenced(context.Background(), []eventqueue.Fence{f6}, m6); !errors.Is(err, ErrFenceBusy) || len(api.sent) != 0 {
		t.Fatalf("busy: %v", err)
	}
	g, api2, _, _ := fixture(t)
	api2.err = errors.New("net")
	if err := g.PublishFenced(context.Background(), []eventqueue.Fence{f5, f6}, m5, m6); err == nil {
		t.Fatal("a failed send was swallowed")
	}
	api2.err = nil
	// the failed position stays recorded: the retry of the same message is accepted, so nothing is lost
	if err := g.PublishFenced(context.Background(), []eventqueue.Fence{f5, f6}, m5, m6); err != nil || len(api2.sent) != 2 {
		t.Fatalf("retry after failure: %v sent %d", err, len(api2.sent))
	}
}

func TestFencedRefusals(t *testing.T) {
	f, api, _, _ := fixture(t)
	f5, m5 := at(5, "d5")
	if err := f.Publish(context.Background(), m5); !errors.Is(err, ErrUnfenced) {
		t.Fatal("an unfenced publish must be refused")
	}
	if err := f.PublishFenced(context.Background(), nil, m5); !errors.Is(err, queue.ErrBadMessage) {
		t.Fatal("fence count mismatch")
	}
	bad := f5
	bad.Workspace = uuid.New()
	if err := f.PublishFenced(context.Background(), []eventqueue.Fence{bad}, m5); !errors.Is(err, queue.ErrBadMessage) {
		t.Fatal("fence of another workspace")
	}
	tx := db.WithTxInfo(context.Background(), db.TxInfo{Workspace: wsA})
	if err := f.PublishFenced(tx, []eventqueue.Fence{f5}, m5); !errors.Is(err, queue.ErrInTransaction) || len(api.sent) != 0 {
		t.Fatalf("inside a transaction: %v", err)
	}
	if _, err := NewFencedSQS(nil, nil, nil, 0, 0); err == nil {
		t.Fatal("nil wiring")
	}
}
