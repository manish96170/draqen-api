//go:build dbtest

package lockorder

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// lockTimeout is the contract's per-statement lock budget (data-model/02 3.1); every transaction proves it is in force.
const lockTimeout = "2s"

const beginSQL = "SELECT pg_backend_pid(), set_config('app.workspace_id', $1, true) <> '', set_config('lock_timeout', '2s', true) <> ''"

// counts of one iteration: transactions that began and committed, waits where the peer was observed blocked behind this side
// (pg_blocking_pids of the peer contains this side's backend pid), and those at the sync-id allocation.
type counts struct{ begun, committed, waits, syncWaits atomic.Int64 }

// uids gives every transaction of the process unique row ids.
var uids atomic.Int64

func init() { uids.Store(1_000_000) }

// side is one transaction of a pair. reached[k] closes when step k has completed; done closes when the transaction ended.
type side struct {
	shape   shape
	pid     atomic.Int32
	begun   chan struct{}
	atSync  chan struct{}
	held    chan struct{}
	reached []chan struct{}
	done    chan struct{}
}

func newSide(s shape) *side {
	r := make([]chan struct{}, len(s.steps))
	for i := range r {
		r[i] = make(chan struct{})
	}
	return &side{shape: s, begun: make(chan struct{}), atSync: make(chan struct{}), held: make(chan struct{}), reached: r, done: make(chan struct{})}
}

// runTx runs one side. Before its next_sync_id step it rendezvous with the peer (both are about to allocate), so the allocation always
// contends: one holds the workspace_sync row lock until commit and the other is observed blocked.
func runTx(ctx context.Context, pool *pgxpool.Pool, c *counts, me, peer *side, ws string, p params, check bool) error {
	defer close(me.done)
	tx, err := pool.Begin(ctx)
	if err != nil {
		close(me.begun)
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	pid, err := beginChecked(ctx, tx, ws)
	if err != nil {
		close(me.begun)
		return err
	}
	c.begun.Add(1)
	me.pid.Store(pid)
	close(me.begun)
	select {
	case <-peer.begun:
	case <-ctx.Done():
		return ctx.Err()
	}
	ran, err := runSteps(ctx, pool, tx, c, me, peer, p)
	if err != nil {
		return err
	}
	if ok, _ := legal(ran); check && !ok {
		return errContract
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	c.committed.Add(1)
	return nil
}

var errContract = errors.New("executed statements violate syncid.Violates")

// runIteration runs the two shapes concurrently in one workspace; every error is counted by SQLSTATE.
func runIteration(parent context.Context, pool *pgxpool.Pool, st *stats, a, b shape, ws string, n int64, check bool) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	sa, sb := newSide(a), newSide(b)
	var wg sync.WaitGroup
	var c counts
	for _, pr := range [][2]*side{{sa, sb}, {sb, sa}} {
		wg.Add(1)
		go func(me, peer *side) {
			defer wg.Done()
			if err := runTx(ctx, pool, &c, me, peer, ws, params{uid: uids.Add(1), n: n}, check); err != nil {
				st.fail(err)
				cancel()
			}
		}(pr[0], pr[1])
	}
	wg.Wait()
	st.iterations.Add(1)
	st.begun.Add(c.begun.Load())
	st.committed.Add(c.committed.Load())
	st.waits.Add(c.waits.Load())
	st.syncWaits.Add(c.syncWaits.Load())
	if c.syncWaits.Load() > 0 {
		st.overlapped.Add(1)
	}
}

// runPair runs lanes workspaces in parallel (one per lane) until the deadline; the first failure stops the pair.
func runPair(ctx context.Context, pool *pgxpool.Pool, st *stats, a, b shape, wss []string, dur time.Duration, check bool) {
	var wg sync.WaitGroup
	end := time.Now().Add(dur)
	for _, ws := range wss {
		wg.Add(1)
		go func(ws string) {
			defer wg.Done()
			for n := int64(0); n == 0 || (time.Now().Before(end) && st.failures() == 0 && ctx.Err() == nil); n++ {
				runIteration(ctx, pool, st, a, b, ws, n, check)
			}
		}(ws)
	}
	wg.Wait()
}
