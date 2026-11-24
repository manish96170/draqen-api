//go:build dbtest

package eventqueue_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/events/eventqueue"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// RULE-11: replaying 10,000 events (every one delivered twice, 16 workers) yields identical consumer state: each event handled exactly once and
// exactly one inbox row per event.
func TestReplayOf10000EventsIsIdempotent(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	const total = 10000
	seed(t, e.admin, ws, 1, total, "events-rules")
	rows, err := e.admin.Query(context.Background(), "SELECT id, created_at FROM outbox")
	if err != nil {
		t.Fatal(err)
	}
	var refs [][]byte
	for rows.Next() {
		var id uuid.UUID
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(map[string]any{"v": 1, "outbox_id": id, "created_at": at, "type": "issue.created"})
		refs = append(refs, b)
	}
	rows.Close()
	if len(refs) != total {
		t.Fatalf("seeded %d", len(refs))
	}
	c := &probe{name: "state"}
	d := dispatcher(t, e, nil, c)
	work := make(chan []byte)
	var wg sync.WaitGroup
	start := time.Now()
	for w := 0; w < 16; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := range work {
				if err := d.Deliver(context.Background(), "events-rules", ws, events.DispatchKind, r); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	for pass := 0; pass < 2; pass++ {
		for _, r := range refs {
			work <- r
		}
	}
	close(work)
	wg.Wait()
	once := 0
	for _, n := range c.seen {
		if n == 1 {
			once++
		}
	}
	inbox := scalar[int](t, e.admin, "SELECT count(DISTINCT event_id) FROM consumer_inbox WHERE consumer = 'state'")
	t.Logf("replayed %d deliveries in %v: %d events handled once, %d inbox rows", 2*total, time.Since(start).Round(time.Second), once, inbox)
	if len(c.seen) != total || once != total || inbox != total || scalar[int](t, e.admin, "SELECT count(*) FROM consumer_inbox") != total {
		t.Fatalf("state differs: %d handled, %d exactly once, %d inbox rows", len(c.seen), once, inbox)
	}
}

// End to end on the Postgres queue: relay (jobs rows in its own transaction) -> Subscribe -> Dispatcher -> consumer, workspace and instance events.
func TestRelayToConsumerThroughThePostgresQueue(t *testing.T) {
	e := startPG(t)
	d := e.open(t)
	a, b := uuid.New(), uuid.New()
	seed(t, e.admin, a, 1, 40, "events-rules")
	seed(t, e.admin, b, 1, 40, "events-rules", "events-index")
	seed(t, e.admin, uuid.Nil, 1, 5, "events-rules")
	q := queue.NewPostgresWith(d, clock.System(), queue.PGOpts{IdleBackoff: 10 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	c := &probe{name: "rules"}
	disp, _ := events.NewDispatcher(events.DispatcherConfig{DB: d, Consumers: func(q string) []events.Consumer {
		if q == "events-rules" {
			return []events.Consumer{c}
		}
		return nil
	}})
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	go q.Subscribe(ctx, "events-rules", eventqueue.Handler(disp, "events-rules"), queue.SubOpts{Concurrency: 4})
	r := newRelayDB(t, d, eventqueue.NewPublisher(q), nil)
	if n, err := r.Sweep(ctx, 0); err != nil || n != 85 {
		t.Fatalf("relayed %d, err %v", n, err)
	}
	for {
		c.mu.Lock()
		n := len(c.seen)
		c.mu.Unlock()
		if n == 85 {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("consumer saw %d of 85 events", n)
		}
		time.Sleep(50 * time.Millisecond)
	}
	for id, n := range c.seen {
		if n != 1 {
			t.Fatalf("event %s handled %d times", id, n)
		}
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM jobs WHERE queue = 'events-index' AND state = 'queued'") != 40 {
		t.Fatal("the second topic was not queued")
	}
}
