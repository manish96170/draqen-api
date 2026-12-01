//go:build dbtest

package scheduler_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/scheduler"
)

// tick-jobs: queued, undispatched, older than 30 s; two sweeps run in parallel, each job is dispatched exactly once; a dispatch error
// keeps the marks of the jobs sent before it; the 30 s age test uses the database clock.
func TestTickJobsRepublishOnce(t *testing.T) {
	admin, sys := startPG(t)
	ctx := context.Background()
	seed := `INSERT INTO jobs (id, workspace_id, queue, kind, created_at) SELECT gen_random_uuid(), NULL, 'jobs-bulk', 'system.daily', now() - interval '2 minutes' FROM generate_series(1, 700)`
	if _, err := admin.Exec(ctx, seed); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO jobs (id, queue, kind) VALUES (gen_random_uuid(), 'jobs-bulk', 'system.daily')`); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	seen := map[uuid.UUID]int{}
	a, b := openDB(t, sys), openDB(t, sys)
	send := func(_ context.Context, j scheduler.PendingJob) error {
		mu.Lock()
		defer mu.Unlock()
		seen[j.ID]++
		return nil
	}
	var wg sync.WaitGroup
	for _, c := range []db.DB{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := scheduler.Republish(ctx, c, send); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(seen) != 700 {
		t.Fatalf("dispatched %d jobs, want 700 (the fresh one must wait)", len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("job %s dispatched %d times", id, n)
		}
	}
	var left int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE dispatched_at IS NULL`).Scan(&left); err != nil || left != 1 {
		t.Fatalf("undispatched=%d err=%v, want only the fresh job", left, err)
	}
}

// A failing job is skipped, the others are sent and marked, and the run succeeds; when every job fails the error is returned and nothing
// is marked (never "queue empty").
func TestTickJobsDispatchErrors(t *testing.T) {
	admin, sys := startPG(t)
	ctx := context.Background()
	if _, err := admin.Exec(ctx, `INSERT INTO jobs (id, queue, kind, created_at) SELECT gen_random_uuid(), 'jobs-bulk', 'system.daily', now() - interval '2 minutes' FROM generate_series(1, 10)`); err != nil {
		t.Fatal(err)
	}
	d := openDB(t, sys)
	var n atomic.Int64
	boom := errors.New("injected")
	if err := scheduler.Republish(ctx, d, func(context.Context, scheduler.PendingJob) error {
		if n.Add(1) == 4 {
			return boom
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var marked int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE dispatched_at IS NOT NULL`).Scan(&marked); err != nil || marked != 9 {
		t.Fatalf("marked=%d err=%v, want 9 (one skipped)", marked, err)
	}
	if err := scheduler.Republish(ctx, d, func(context.Context, scheduler.PendingJob) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("all failing: %v", err)
	}
}
