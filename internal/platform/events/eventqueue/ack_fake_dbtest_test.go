//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/events/eventqueue"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

var fifoURLs = map[string]string{"events-rules": "sqs.test/events-rules.fifo", "events-index": "sqs.test/events-index.fifo"}

// fifoSQS is a FIFO transport fake (no AWS): it drops an entry whose dedupe id it accepted less than five minutes ago, like SQS, and can reject,
// lose, time out after accepting, or hold the first send until released.
type fifoSQS struct {
	mu     sync.Mutex
	clk    *clock.FakeClock
	seen   map[string]time.Time
	out    []delivery // what a consumer would receive, in order, after the dedupe
	calls  [][]string // dedupe ids of every SendBatch call, accepted or not
	reject func(dedupeID string) bool
	lose   func(dedupeID string) bool // accepted and acknowledged but never delivered
	unsure int                        // the next calls accept every entry and then return a transport error (unknown outcome)
	hold   chan struct{}              // the first call blocks until closed, before accepting anything
	inCall chan struct{}              // closed when the held call has arrived
}

type delivery struct {
	queue string
	e     queue.BatchEntry
}

func newFifo() *fifoSQS {
	return &fifoSQS{clk: clock.Fake(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)), seen: map[string]time.Time{}}
}

func (f *fifoSQS) SendBatch(_ context.Context, url string, es []queue.BatchEntry) (queue.BatchResult, error) {
	f.mu.Lock()
	var ids []string
	for _, e := range es {
		ids = append(ids, e.DedupeID)
	}
	f.calls = append(f.calls, ids)
	if h := f.hold; h != nil {
		f.hold = nil
		close(f.inCall)
		f.mu.Unlock()
		<-h
		f.mu.Lock()
	}
	defer f.mu.Unlock()
	var res queue.BatchResult
	for _, e := range es {
		if f.reject != nil && f.reject(e.DedupeID) {
			res.Failed = append(res.Failed, queue.BatchFailure{ID: e.ID, Code: "Throttled", Retryable: true})
			continue
		}
		now := f.clk.Now()
		if at, ok := f.seen[e.DedupeID]; ok && now.Sub(at) < 5*time.Minute {
			continue
		}
		f.seen[e.DedupeID] = now
		if f.lose == nil || !f.lose(e.DedupeID) {
			f.out = append(f.out, delivery{strings.TrimSuffix(strings.TrimPrefix(url, "sqs.test/"), ".fifo"), e})
		}
	}
	if f.unsure > 0 {
		f.unsure--
		return queue.BatchResult{}, errors.New("timeout")
	}
	return res, nil
}

func (f *fifoSQS) delivered() []delivery {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]delivery(nil), f.out...)
}

func (f *fifoSQS) callCount() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }

func ackRelay(t *testing.T, d db.DB, f *fifoSQS, m *metrics) *events.PGRelay {
	return ackRelayN(t, d, f, m, 0)
}

func ackRelayN(t *testing.T, d db.DB, f *fifoSQS, m *metrics, batch int) *events.PGRelay {
	t.Helper()
	q, err := queue.NewSQSFIFO(f, fifoURLs, f.clk)
	if err != nil {
		t.Fatal(err)
	}
	cfg := events.RelayConfig{DB: d, Publisher: eventqueue.NewAckedPublisher(q), Backoff: time.Millisecond, Batch: batch}
	if m != nil {
		cfg.Metrics = m
	}
	r, err := events.NewRelay(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// feed hands the deliveries to the dispatcher as the SQS handler would (body decoded, group and dedupe keys from the body).
func feed(t *testing.T, d *events.Dispatcher, ds []delivery) {
	t.Helper()
	for _, x := range ds {
		m, err := queue.DecodeSQSBody(x.queue, x.e.Body)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Deliver(context.Background(), x.queue, m.WorkspaceID, m.Kind, m.Payload); err != nil {
			t.Fatal(err)
		}
	}
}

// qprobe is a probe on the queue it is told to listen to.
type qprobe struct {
	probe
	q string
}

func (p *qprobe) Queue() string { return p.q }

func (p *qprobe) order() (ids []uuid.UUID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, e := range p.envs {
		ids = append(ids, e.ID)
	}
	return ids
}

func (e env) clearBackoff(t *testing.T) {
	t.Helper()
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET next_attempt_at = NULL"); err != nil {
		t.Fatal(err)
	}
}

// ids returns the outbox ids of a workspace in position order.
func (e env) ids(t *testing.T, ws uuid.UUID) (out []uuid.UUID) {
	t.Helper()
	rows, err := e.admin.Query(context.Background(), "SELECT id FROM outbox WHERE workspace_id = $1 ORDER BY sync_id, seq", ws)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

func (e env) fence(t *testing.T, ws uuid.UUID) (leader *string, ref string) {
	t.Helper()
	if err := e.admin.QueryRow(context.Background(), "SELECT leader_id, last_relayed_ref::text FROM outbox_relay_state WHERE relay_name = 'fence:' || $1::text", ws).Scan(&leader, &ref); err != nil {
		t.Fatal(err)
	}
	return leader, ref
}
