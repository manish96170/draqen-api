//go:build dbtest

package queue_test

import (
	"context"
	"math/rand"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// groupProbe counts, inside the handlers, how many jobs of one (workspace, group) overlap.
type groupProbe struct {
	mu         sync.Mutex
	running    map[string]int
	violations atomic.Int64
	done       atomic.Int64
}

func (g *groupProbe) handle(_ context.Context, d queue.Delivery) error {
	k := d.WorkspaceID.String() + "/" + d.GroupKey
	g.mu.Lock()
	g.running[k]++
	if g.running[k] > 1 {
		g.violations.Add(1)
	}
	g.mu.Unlock()
	time.Sleep(time.Duration(rand.Intn(3)) * time.Millisecond)
	g.mu.Lock()
	g.running[k]--
	g.mu.Unlock()
	g.done.Add(1)
	return nil
}

// produce commits in a different order from the ids it generated: the interleaving behind review B01.
func produce(ctx context.Context, t *testing.T, app string, n int, wss []uuid.UUID) {
	c, err := pgx.Connect(ctx, app)
	if err != nil {
		t.Error(err)
		return
	}
	defer c.Close(ctx)
	for i := 0; i < n; i++ {
		id, _ := uuid.NewV7()
		tx, err := c.Begin(ctx)
		if err != nil {
			t.Error(err)
			return
		}
		w := wss[rand.Intn(len(wss))]
		if _, err = tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, w); err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO jobs (id, workspace_id, queue, kind, group_key, run_at) VALUES ($1, $2, 'jobs-bulk', 'test.noop', $3, now() - interval '1 minute')`,
				id, w, []string{"g1", "g2", "g3"}[rand.Intn(3)])
		}
		if err != nil {
			t.Error(err)
			return
		}
		time.Sleep(time.Duration(rand.Intn(8)) * time.Millisecond)
		if err = tx.Commit(ctx); err != nil {
			t.Error(err)
			return
		}
	}
}

func TestGroupSerialUnderConcurrentEnqueueAndClaim(t *testing.T) {
	admin, app, sys := startPG(t)
	q := queue.NewPostgresWith(openDB(t, app, sys), newClock(), queue.PGOpts{IdleBackoff: 2 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const producers, per = 12, 25
	probe, wss := &groupProbe{running: map[string]int{}}, []uuid.UUID{uuid.New(), uuid.New()}
	subDone := make(chan struct{})
	go func() {
		defer close(subDone)
		_ = q.Subscribe(ctx, "jobs-bulk", probe.handle, queue.SubOpts{Concurrency: 16})
	}()
	var wg sync.WaitGroup
	for p := 0; p < producers; p++ {
		wg.Add(1)
		go func() { defer wg.Done(); produce(ctx, t, app, per, wss) }()
	}
	worst := make(chan int, 1)
	sc := connect(t, sys)
	go func() { worst <- sampleWorst(ctx, sc) }()
	wg.Wait()
	eventually(t, "all jobs ran", func() bool { return probe.done.Load() == producers*per })
	cancel()
	<-subDone
	if v := probe.violations.Load(); v != 0 {
		t.Fatalf("%d handler overlaps inside one group", v)
	}
	if w := <-worst; w > 1 {
		t.Fatalf("table showed %d running rows of one group", w)
	}
	if n := count(t, admin, "state <> 'succeeded'"); n != 0 {
		t.Fatalf("%d rows not succeeded", n)
	}
}

func sampleWorst(ctx context.Context, admin *pgx.Conn) (worst int) {
	for ctx.Err() == nil {
		var n int
		if err := admin.QueryRow(context.Background(), `SELECT coalesce(max(c), 0) FROM (SELECT count(*) c FROM jobs WHERE state = 'running' AND group_key IS NOT NULL
		  GROUP BY queue, workspace_id, group_key) s`).Scan(&n); err == nil {
			worst = max(worst, n)
		}
		time.Sleep(time.Millisecond)
	}
	return worst
}
