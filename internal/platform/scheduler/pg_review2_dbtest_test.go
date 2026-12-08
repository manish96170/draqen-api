//go:build dbtest

package scheduler_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/scheduler"
)

// The policy contains the nil UUID, but is logically unrestricted (second review R2-B01).
func TestBroadPolicyOrTrueFailsClosed(t *testing.T) {
	admin, sys := startPG(t)
	ctx := context.Background()
	_, err := admin.Exec(ctx, `DROP POLICY system_runs ON daily_job_runs;
 CREATE POLICY system_runs ON daily_job_runs TO draqen_system USING (workspace_id = '00000000-0000-0000-0000-000000000000'::uuid OR true) WITH CHECK (workspace_id = '00000000-0000-0000-0000-000000000000'::uuid OR true)`)
	if err != nil {
		t.Fatal(err)
	}
	if err := scheduler.Verify(ctx, openDB(t, sys), true); !errors.Is(err, scheduler.ErrNotActivated) {
		t.Fatalf("broad OR true policy accepted: %v", err)
	}
}

func TestFivePoisonJobsDoNotStarveOtherTenant(t *testing.T) {
	admin, sys := startPG(t)
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	_, err := admin.Exec(ctx, `INSERT INTO jobs (id,workspace_id,queue,kind,created_at) SELECT gen_random_uuid(),$1,'jobs-bulk','system.daily',now()-interval '2 hours'+(g*interval '1 second') FROM generate_series(1,5) g`, a)
	if err != nil {
		t.Fatal(err)
	}
	_, err = admin.Exec(ctx, `INSERT INTO jobs (id,workspace_id,queue,kind,created_at) VALUES (gen_random_uuid(),$1,'jobs-bulk','system.daily',now()-interval '1 hour')`, b)
	if err != nil {
		t.Fatal(err)
	}
	var sent atomic.Int64
	_ = scheduler.Republish(ctx, openDB(t, sys), func(_ context.Context, j scheduler.PendingJob) error {
		if j.Workspace == a {
			return errors.New("poison")
		}
		sent.Add(1)
		return nil
	})
	if sent.Load() != 1 {
		t.Fatalf("healthy tenant starved after 5 poison jobs: sent=%d", sent.Load())
	}
}

// A contender that loses the lock is told the leader has not committed (retryable), never success; once the leader failed, the slot runs.
func TestContenderIsBusyUntilLeaderCommits(t *testing.T) {
	_, sys := startPG(t)
	a, b := openDB(t, sys), openDB(t, sys)
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	tick := scheduler.Tick{Name: "tick-t", Cadence: time.Minute, Run: func(context.Context, time.Time) error { close(started); <-release; return errors.New("fail") }}
	go func() { defer close(done); _, _ = lead(t, context.Background(), a, tick, slot) }()
	<-started
	if ok, err := lead(t, context.Background(), b, tick, slot); ok || !errors.Is(err, scheduler.ErrLeaderBusy) {
		t.Fatalf("contender while the leader is open: ran=%v err=%v", ok, err)
	}
	close(release)
	<-done
	var n atomic.Int64
	if ok, err := lead(t, context.Background(), b, counting(&n, 0, nil), slot); !ok || err != nil {
		t.Fatalf("takeover after the failed leader: ran=%v err=%v", ok, err)
	}
}

// R2-B02 (republish path): a stale leader checks the leader transaction before every send, so after losing the lock it sends nothing more;
// the send in flight when it lost the lock is the only one that can duplicate (consumers dedupe by jobs.id).
func TestStaleRepublishStopsSending(t *testing.T) {
	admin, sys := startPG(t)
	ctx := context.Background()
	if _, err := admin.Exec(ctx, `INSERT INTO jobs (id, queue, kind, created_at) SELECT gen_random_uuid(), 'jobs-bulk', 'system.daily', now() - interval '2 minutes' FROM generate_series(1, 20)`); err != nil {
		t.Fatal(err)
	}
	a, b := openDB(t, sys), openDB(t, sys)
	var staleSends, followSends atomic.Int64
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	once := sync.Once{}
	jobsTick := func(send scheduler.Dispatcher) scheduler.Tick {
		ts, _ := scheduler.Platform(scheduler.PlatformDeps{Outbox: func(context.Context) error { return nil }, Jobs: send, Reap: func(context.Context) error { return nil }})
		return ts[1]
	}
	stale := jobsTick(func(context.Context, scheduler.PendingJob) error {
		staleSends.Add(1)
		once.Do(func() { close(started); <-release })
		return nil
	})
	go func() { defer close(done); _, _ = lead(t, ctx, a, stale, slot) }()
	<-started
	if _, err := admin.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE usename = 'draqen_system' AND state LIKE 'idle in transaction%'`); err != nil {
		t.Fatal(err)
	}
	follower := jobsTick(func(context.Context, scheduler.PendingJob) error { followSends.Add(1); return nil })
	var ran bool
	for i := 0; i < 50 && !ran; i++ {
		time.Sleep(100 * time.Millisecond)
		ran, _ = lead(t, ctx, b, follower, slot)
	}
	close(release)
	<-done
	if !ran || followSends.Load() != 20 || staleSends.Load() != 1 {
		t.Fatalf("follower ran=%v sent %d, stale sent %d (want 20 and only its in-flight 1)", ran, followSends.Load(), staleSends.Load())
	}
}

// Many tenants are served round-robin behind a 5000-row backlog, and a run stays within 20 loops of 200 rows.
func TestRoundRobinManyTenantsAndBound(t *testing.T) {
	admin, sys := startPG(t)
	ctx := context.Background()
	a := uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO jobs (id, workspace_id, queue, kind, created_at) SELECT gen_random_uuid(), $1, 'jobs-bulk', 'system.daily', now() - interval '3 hours' + (g * interval '1 millisecond') FROM generate_series(1, 5000) g`, a); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO jobs (id, workspace_id, queue, kind, created_at) SELECT gen_random_uuid(), gen_random_uuid(), 'jobs-bulk', 'system.daily', now() - interval '1 hour' + (g * interval '1 second') FROM generate_series(1, 30) g`); err != nil {
		t.Fatal(err)
	}
	var others atomic.Int64
	err := scheduler.Republish(ctx, openDB(t, sys), func(_ context.Context, j scheduler.PendingJob) error {
		if j.Workspace != a {
			others.Add(1)
		}
		return nil
	})
	var marked int
	if e := admin.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE dispatched_at IS NOT NULL`).Scan(&marked); err != nil || e != nil || marked != 4000 || others.Load() != 30 {
		t.Fatalf("marked=%d (want 4000 = 20 x 200) others=%d (want all 30) err=%v/%v", marked, others.Load(), err, e)
	}
}
