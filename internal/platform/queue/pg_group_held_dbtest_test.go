//go:build dbtest

package queue_test

import (
	"context"
	"math/rand"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// holder is a worker that keeps its claim transaction open for a few milliseconds before it commits (widening the window the claim race
// lives in), then runs the job under the same overlap probe as the real workers and finishes it.
func holder(ctx context.Context, t *testing.T, d db.DB, q *queue.PG, sys string, probe *groupProbe) {
	c := connect(t, sys)
	for ctx.Err() == nil {
		var id uuid.UUID
		var ok bool
		err := d.WithTx(ctx, db.TxOptions{System: true}, func(ctx context.Context, tx db.Tx) (e error) {
			id, ok, e = q.ClaimInTx(ctx, tx, "jobs-bulk")
			time.Sleep(time.Duration(rand.Intn(6)) * time.Millisecond)
			return e
		})
		if err != nil || !ok {
			time.Sleep(time.Millisecond)
			continue
		}
		var ws uuid.UUID
		var g string
		if err := c.QueryRow(ctx, `SELECT workspace_id, group_key FROM jobs WHERE id = $1`, id).Scan(&ws, &g); err != nil {
			return
		}
		_ = probe.handle(ctx, queue.Delivery{Message: queue.Message{WorkspaceID: ws, GroupKey: g}})
		if _, err := c.Exec(ctx, `UPDATE jobs SET state = 'succeeded', locked_by = NULL, locked_until = NULL WHERE id = $1`, id); err != nil {
			return
		}
	}
}

// The claim mutants of the second review (lock removed, gate dropped from the re-check, re-check before the lock) all produce overlaps here:
// producers commit out of id order on two shared workspaces, real workers and slow claim holders contend for the same three groups.
func TestGroupSerialWithHeldClaims(t *testing.T) {
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	q := queue.NewPostgresWith(d, newClock(), queue.PGOpts{IdleBackoff: 2 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const producers, per = 12, 30
	probe, wss := &groupProbe{running: map[string]int{}}, []uuid.UUID{uuid.New(), uuid.New()}
	var bg sync.WaitGroup
	bg.Add(1)
	go func() {
		defer bg.Done()
		_ = q.Subscribe(ctx, "jobs-bulk", probe.handle, queue.SubOpts{Concurrency: 8})
	}()
	for i := 0; i < 6; i++ {
		bg.Add(1)
		go func() { defer bg.Done(); holder(ctx, t, d, q, sys, probe) }()
	}
	worst := make(chan int, 1)
	sc := connect(t, sys)
	go func() { worst <- sampleWorst(ctx, sc) }()
	var wg sync.WaitGroup
	for p := 0; p < producers; p++ {
		wg.Add(1)
		go func() { defer wg.Done(); produce(ctx, t, app, per, wss) }()
	}
	wg.Wait()
	eventually(t, "all rows finished", func() bool { return count(t, admin, "state = 'succeeded'") == producers*per })
	cancel()
	bg.Wait()
	if v := probe.violations.Load(); v != 0 {
		t.Fatalf("%d overlaps inside one group", v)
	}
	if w := <-worst; w > 1 {
		t.Fatalf("table showed %d running rows of one group", w)
	}
}
