//go:build dbtest

package queue_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// recRouter routes every placement to one database and records the roles it was asked for (ADR-013: one database per placement).
type recRouter struct {
	db    db.DB
	mu    sync.Mutex
	roles map[db.Role]int
	refs  map[string]bool
}

func (r *recRouter) For(_ context.Context, p tenancy.Placement, role db.Role) (db.DB, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.roles[role]++
	r.refs[p.DatabaseRef] = true
	return r.db, nil
}
func (r *recRouter) Stats() []db.PoolStat { return nil }
func (r *recRouter) Evict(string)         {}

func routedDB(t *testing.T, app, sys string) (db.DB, *recRouter) {
	t.Helper()
	rr := &recRouter{db: openDB(t, app, sys), roles: map[db.Role]int{}, refs: map[string]bool{}}
	d, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileWorker, Router: rr}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d, rr
}

// On a routed DB an adapter without a placement refuses every entry point with the database's own error and does nothing.
func TestRoutedDBWithoutPlacementFailsLoudly(t *testing.T) {
	admin, app, sys := startPG(t)
	d, _ := routedDB(t, app, sys)
	q := queue.NewPostgresWith(d, newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	ctx := context.Background()
	h := func(context.Context, queue.Delivery) error { t.Error("delivered"); return nil }
	if err := q.Subscribe(ctx, "jobs-bulk", h, queue.SubOpts{}); !errors.Is(err, db.ErrNoPlacement) {
		t.Fatalf("Subscribe: %v", err)
	}
	if _, err := q.Reap(ctx); !errors.Is(err, db.ErrNoPlacement) {
		t.Fatalf("Reap: %v", err)
	}
	if err := q.Publish(ctx, msg("jobs-bulk", "test.noop", uuid.New(), `{}`)); !errors.Is(err, db.ErrNoPlacement) {
		t.Fatalf("Publish: %v", err)
	}
	if count(t, admin, "true") != 0 {
		t.Fatal("rows written without a placement")
	}
}

// With a placement every transaction (gate, claim, load, finish, reap, publish, events) is routed; the app role serves tenant work and the
// system role only the narrow parts.
func TestRoutedDBWithPlacementRunsEveryPath(t *testing.T) {
	admin, app, sys := startPG(t)
	d, rr := routedDB(t, app, sys)
	pl := &tenancy.Placement{DatabaseRef: "db-1", Tier: tenancy.TierPooled, Status: tenancy.StatusActive, Epoch: 1}
	clk := newClock()
	q := queue.NewPostgresWith(d, clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1, Placement: pl})
	ws := uuid.New()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := q.Publish(ctx, msg("jobs-bulk", "test.loud", ws, `{}`), msg("jobs-bulk", "test.noop", uuid.Nil, `{}`)); err != nil {
		t.Fatal(err)
	}
	go q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { return queue.Permanent(errors.New("x")) }, queue.SubOpts{Concurrency: 2})
	eventually(t, "both dead through the router", func() bool { return count(t, admin, "state = 'dead'") == 2 })
	if _, err := q.Reap(ctx); err != nil {
		t.Fatal(err)
	}
	if outboxCount(t, admin, "system.dlq_message_received") != 1 {
		t.Fatal("tenant DLQ event missing on the routed path")
	}
	rr.mu.Lock()
	defer rr.mu.Unlock()
	if rr.roles[db.RoleSystem] == 0 || len(rr.refs) != 1 || !rr.refs["db-1"] {
		t.Fatalf("routing %v %v", rr.roles, rr.refs)
	}
}

// A read-only placement refuses writes: the claim fails closed instead of running work.
func TestReadOnlyPlacementDoesNotClaim(t *testing.T) {
	admin, app, sys := startPG(t)
	d, _ := routedDB(t, app, sys)
	pl := &tenancy.Placement{DatabaseRef: "db-1", Status: tenancy.StatusReadOnly}
	q := queue.NewPostgresWith(d, newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1, Placement: pl})
	if err := q.Subscribe(context.Background(), "jobs-bulk", func(context.Context, queue.Delivery) error { return nil }, queue.SubOpts{}); !errors.Is(err, tenancy.ErrTenantReadOnly) {
		t.Fatalf("Subscribe on a read-only placement: %v", err)
	}
	if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`)); !errors.Is(err, tenancy.ErrTenantReadOnly) {
		t.Fatalf("Publish on a read-only placement: %v", err)
	}
	if count(t, admin, "true") != 0 {
		t.Fatal("a row was written on a read-only placement")
	}
}
