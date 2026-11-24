//go:build dbtest

package queue_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func TestClaimExactlyOnceUnder16Workers(t *testing.T) {
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	q := queue.NewPostgres(d, newClock(), queue.PGOpts{IdleBackoff: 10 * time.Millisecond})
	const total = 400
	ws := uuid.New()
	var batch []queue.Message
	for i := 0; i < total; i++ {
		batch = append(batch, msg("jobs-bulk", "test.noop", ws, `{"v":1}`))
	}
	if err := q.Publish(context.Background(), batch...); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	seen := map[string]int{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- q.Subscribe(ctx, "jobs-bulk", func(_ context.Context, dl queue.Delivery) error {
			mu.Lock()
			seen[dl.ID]++
			mu.Unlock()
			return nil
		}, queue.SubOpts{Concurrency: 16})
	}()
	eventually(t, "all jobs succeeded", func() bool { return count(t, admin, "state = 'succeeded'") == total })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(seen) != total {
		t.Fatalf("ran %d distinct jobs, want %d", len(seen), total)
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("job %s ran %d times", id, n)
		}
	}
	if n := count(t, admin, "attempts <> 1"); n != 0 {
		t.Fatalf("%d rows with attempts <> 1", n)
	}
}

func TestGroupKeyRunsSeriallyInOrder(t *testing.T) {
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	q := queue.NewPostgres(d, newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond})
	ws := uuid.New()
	groups, per := []string{"issue:a", "issue:b", "issue:c"}, 12
	for i := 0; i < per; i++ {
		for _, g := range groups {
			m := msg("jobs-bulk", "test.noop", ws, `{"i":`+idOf(i)+`}`)
			m.GroupKey = g
			if err := q.Publish(context.Background(), m); err != nil {
				t.Fatal(err)
			}
		}
	}
	var mu sync.Mutex
	running, order := map[string]int{}, map[string][]string{}
	var maxRun int
	ctx, cancel := context.WithCancel(context.Background())
	go q.Subscribe(ctx, "jobs-bulk", func(_ context.Context, dl queue.Delivery) error {
		mu.Lock()
		running[dl.GroupKey]++
		maxRun = max(maxRun, running[dl.GroupKey])
		order[dl.GroupKey] = append(order[dl.GroupKey], string(dl.Payload))
		mu.Unlock()
		time.Sleep(3 * time.Millisecond)
		mu.Lock()
		running[dl.GroupKey]--
		mu.Unlock()
		return nil
	}, queue.SubOpts{Concurrency: 16})
	eventually(t, "all succeeded", func() bool { return count(t, admin, "state = 'succeeded'") == per*len(groups) })
	cancel()
	if maxRun != 1 {
		t.Fatalf("a group ran %d jobs at once", maxRun)
	}
	for g, o := range order {
		for i, p := range o {
			if p != `{"i": `+idOf(i)+`}` {
				t.Fatalf("group %s ran out of order at %d: %s", g, i, p)
			}
		}
	}
}

func TestPriorityThenRunAtOrder(t *testing.T) {
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	clk := newClock()
	q := queue.NewPostgres(d, clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond})
	ws := uuid.New()
	for _, p := range []int{9, 5, 1, 7, 1, 3} {
		if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", ws, `{}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(context.Background(), `UPDATE jobs SET priority = $1 WHERE id = (SELECT id FROM jobs WHERE priority = 5 AND state = 'queued' ORDER BY id DESC LIMIT 1)`, p); err != nil {
			t.Fatal(err)
		}
		clk.Advance(time.Millisecond)
	}
	var order []string
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go q.Subscribe(ctx, "jobs-bulk", func(_ context.Context, dl queue.Delivery) error {
		order = append(order, dl.ID)
		return nil
	}, queue.SubOpts{})
	eventually(t, "all succeeded", func() bool { return count(t, admin, "state = 'succeeded'") == 6 })
	cancel()
	time.Sleep(50 * time.Millisecond)
	var got []int
	for _, id := range order {
		var p int
		if err := admin.QueryRow(context.Background(), `SELECT priority FROM jobs WHERE id = $1`, id).Scan(&p); err != nil {
			t.Fatal(err)
		}
		got = append(got, p)
	}
	for i := 1; i < len(got); i++ {
		if got[i] < got[i-1] {
			t.Fatalf("priority order violated: %v", got)
		}
	}
}
