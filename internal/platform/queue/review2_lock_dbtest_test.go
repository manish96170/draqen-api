//go:build dbtest

package queue_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

type overlap struct {
	active     sync.Map
	violations atomic.Int64
	ranA, ranB atomic.Int64
	a, b       uuid.UUID
}

func (o *overlap) handle(_ context.Context, d queue.Delivery) error {
	n, _ := o.active.LoadOrStore(d.WorkspaceID.String()+"/"+d.GroupKey, new(atomic.Int64))
	c := n.(*atomic.Int64)
	if c.Add(1) > 1 {
		o.violations.Add(1)
	}
	if d.WorkspaceID == o.a {
		o.ranA.Add(1)
	} else if d.WorkspaceID == o.b {
		o.ranB.Add(1)
	}
	time.Sleep(4 * time.Millisecond)
	c.Add(-1)
	return nil
}

func insertMany(ctx context.Context, t *testing.T, app string, a, b uuid.UUID) {
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c, e := pgx.Connect(ctx, app)
			if e != nil {
				t.Error(e)
				return
			}
			defer c.Close(context.Background())
			ws := b
			if i%2 == 0 {
				ws = a
			}
			for j := 0; j < 5; j++ {
				id, _ := uuid.NewV7()
				if e = insertTenantJob(ctx, c, id, ws); e != nil {
					t.Error(e)
					return
				}
			}
		}(i)
	}
	wg.Wait()
}

// Tenant B progresses while A's group lock is held; killing the PostgreSQL backend that holds the lock releases the waiters.
func TestReview2LockOwnerDiesAndTenantProgress(t *testing.T) {
	admin, app, sys := startPG(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q := queue.NewPostgresWith(openDB(t, app, sys), newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	o := &overlap{a: uuid.New(), b: uuid.New()}
	h := holdLateClaim(ctx, t, admin, app, sys, o.a, q)
	var pid int
	if err := admin.QueryRow(ctx, `SELECT pid FROM pg_locks WHERE locktype='advisory' AND granted`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if err := h.prod.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	subDone := make(chan struct{})
	go func() {
		defer close(subDone)
		_ = q.Subscribe(ctx, "jobs-bulk", o.handle, queue.SubOpts{Concurrency: 16})
	}()
	insertMany(ctx, t, app, o.a, o.b)
	eventually(t, "tenant B progresses while A's lock is held", func() bool { return o.ranB.Load() > 0 })
	eventually(t, "a worker is waiting on the advisory lock", func() bool { return waiters(admin) })
	if o.ranA.Load() != 0 {
		t.Fatalf("tenant A ran %d handlers before the first claim transaction ended", o.ranA.Load())
	}
	var killed bool
	if err := admin.QueryRow(ctx, `SELECT pg_terminate_backend($1)`, pid).Scan(&killed); err != nil || !killed {
		t.Fatalf("terminate: %v %v", killed, err)
	}
	eventually(t, "claim proceeds after the lock-owning backend dies", func() bool { return o.ranA.Load() > 0 })
	h.free()
	if err := <-h.done; err == nil {
		t.Fatal("terminated connection committed")
	}
	eventually(t, "all 42 rows succeeded", func() bool { return count(t, admin, "state = 'succeeded'") == 42 })
	cancel()
	<-subDone
	if n := o.violations.Load(); n != 0 {
		t.Fatalf("%d overlapping group handlers", n)
	}
}

// insertTenantJob inserts one tenant job as draqen_app under the workspace context (the system role may insert only NULL-workspace jobs).
func insertTenantJob(ctx context.Context, c *pgx.Conn, id, ws uuid.UUID) error {
	tx, err := c.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, ws); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, groupInsert, id, ws); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
