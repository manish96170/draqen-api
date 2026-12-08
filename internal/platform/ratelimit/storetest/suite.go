package storetest

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

// Env is what Run needs from an implementation. Every handle returned by Open and Reopen reads and writes the same backing data.
type Env struct {
	Store  ratelimit.Store
	Reopen func() ratelimit.Store // a new client of the same data (a restarted process)
	SetNow func(time.Time)        // the store's own clock
	Lose   func()                 // the next write commits and then returns an error
	Rows   func() []ratelimit.UsageRow
	// SingleWorkspace is set by a store that serves one workspace per call (APIStore: its transaction is one workspace's). The suite then makes its
	// multi-workspace cases one call per workspace ITSELF, and adds MixedWorkspaceRefused (a call that names two workspaces must fail and write nothing).
	// The environment never splits or regroups a call: a fixture that did would hide the contract.
	SingleWorkspace bool
}

var T0 = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

func wsA() uuid.UUID { return uuid.MustParse("00000000-0000-4000-8000-00000000000a") }
func wsB() uuid.UUID { return uuid.MustParse("00000000-0000-4000-8000-00000000000b") }

func key(ws uuid.UUID, id string) ratelimit.BucketKey {
	return ratelimit.BucketKey{Workspace: ws, Kind: "user", ID: id, Dim: "requests"}
}

func level(t *testing.T, s ratelimit.Store, k ratelimit.BucketKey, capacity float64) float64 {
	t.Helper()
	m, err := s.Merge(context.Background(), []ratelimit.Delta{{Key: k, Capacity: capacity}})
	if err != nil || len(m) != 1 || m[0].Key != k {
		t.Fatalf("read of %+v: %v %v", k, m, err)
	}
	return m[0].Level
}

func add(t *testing.T, s ratelimit.Store, k ratelimit.BucketKey, cost, capacity float64, batch string) {
	t.Helper()
	if _, err := s.Merge(context.Background(), []ratelimit.Delta{{Key: k, Cost: cost, Capacity: capacity, Batch: batch}}); err != nil {
		t.Fatal(err)
	}
}

// Run executes the conformance cases against fresh environments from open. See Pending for what it does not prove.
func Run(t *testing.T, open func(t *testing.T) Env) {
	cases := map[string]func(*testing.T, Env){
		"IdentityAndIsolation": identity, "LeakyBucketMath": bucketMath, "ClockRollback": rollback,
		"ReceiptsMakeReplayExactlyOnce": receipts, "LostAckReplay": lostAck, "UsageUpsert": usageUpsert, "OutputShape": shape,
	}
	cases["MixedWorkspaceRefused"] = mixedRefused
	for name, fn := range cases {
		t.Run(name, func(t *testing.T) {
			env := open(t)
			if name == "MixedWorkspaceRefused" && !env.SingleWorkspace {
				t.Skip("the store accepts several workspaces in one call")
			}
			env.SetNow(T0)
			fn(t, env)
		})
	}
}

func identity(t *testing.T, e Env) {
	add(t, e.Store, key(wsA(), "u"), 5, 100, "b1")
	if level(t, e.Store, key(wsB(), "u"), 100) != 0 {
		t.Fatal("workspace B read workspace A's bucket")
	}
	add(t, e.Store, key(wsB(), "u"), 2, 100, "b2")
	if level(t, e.Store, key(wsA(), "u"), 100) != 5 || (!e.SingleWorkspace && level(t, e.Store, key(uuid.Nil, "u"), 100) != 0) { // a one-workspace store has no global scope
		t.Fatal("buckets of other workspaces or the global scope leaked into this one")
	}
	for _, id := range []string{"a:b", "a%3Ab", "", "a", "b"} {
		add(t, e.Store, key(wsA(), id), 1, 100, "")
	}
	if level(t, e.Store, key(wsA(), "a:b"), 100) != 1 || level(t, e.Store, key(wsA(), "a%3Ab"), 100) != 1 {
		t.Fatal("subject ids with ':' and '%' collided")
	}
}

func bucketMath(t *testing.T, e Env) {
	k := key(wsA(), "m")
	add(t, e.Store, k, 1.5, 3600, "")
	add(t, e.Store, k, 2.25, 3600, "")
	if got := level(t, e.Store, k, 3600); math.Abs(got-3.75) > 1e-9 {
		t.Fatalf("merge is additive: %v", got)
	}
	e.SetNow(T0.Add(2 * time.Second))
	if got := level(t, e.Store, k, 3600); math.Abs(got-1.75) > 1e-9 {
		t.Fatalf("leak is capacity/3600 per second: %v", got)
	}
	add(t, e.Store, k, -10, 3600, "")
	if got := level(t, e.Store, k, 3600); got != 0 {
		t.Fatalf("refund floors at zero: %v", got)
	}
}

func receipts(t *testing.T, e Env) {
	k := key(wsA(), "x")
	add(t, e.Store, k, 3, 100, "same")
	add(t, e.Store, k, 3, 100, "same")
	add(t, e.Reopen(), k, 3, 100, "same")
	if got := level(t, e.Store, k, 100); got != 3 {
		t.Fatalf("a replayed batch was applied again: %v", got)
	}
	add(t, e.Store, k, 3, 100, "other")
	if got := level(t, e.Store, k, 100); got != 6 {
		t.Fatalf("a different batch must apply: %v", got)
	}
	row := ratelimit.UsageRow{Workspace: wsA(), Hour: T0, CredKind: "api_key", CredID: ids.New(), Endpoint: "GET /x", Requests: 1, Cost: 2, Batch: "u1"}
	for _, s := range []ratelimit.Store{e.Store, e.Store, e.Reopen()} {
		if err := s.AddUsage(context.Background(), []ratelimit.UsageRow{row}); err != nil {
			t.Fatal(err)
		}
	}
	if r := e.Rows(); len(r) != 1 || r[0].Requests != 1 {
		t.Fatalf("a replayed usage batch was added again: %+v", r)
	}
}

func lostAck(t *testing.T, e Env) {
	k := key(wsA(), "l")
	e.Lose()
	if _, err := e.Store.Merge(context.Background(), []ratelimit.Delta{{Key: k, Cost: 4, Capacity: 100, Batch: "lost"}}); err == nil {
		t.Fatal("the lost acknowledgement must surface as an error")
	}
	add(t, e.Reopen(), k, 4, 100, "lost")
	if got := level(t, e.Store, k, 100); got != 4 {
		t.Fatalf("committed-but-unacknowledged batch charged %v, want 4 once", got)
	}
}
