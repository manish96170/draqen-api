//go:build dbtest

package lockorder

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manish96170/draqen-api/internal/platform/syncid"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

const (
	ws1 = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	ws2 = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

// total is the interval all 21 pairs run concurrently (60 s by the card; DRAQEN_LOCKORDER_SECONDS overrides, -short uses 6 s).
func total(t *testing.T) time.Duration {
	if v, err := strconv.Atoi(os.Getenv("DRAQEN_LOCKORDER_SECONDS")); err == nil && v > 0 {
		return time.Duration(v) * time.Second
	}
	if testing.Short() {
		return 6 * time.Second
	}
	return 60 * time.Second
}

func TestShapesFollowTheContract(t *testing.T) {
	for _, s := range shapes {
		if ok, at := legal(s.classes()); !ok {
			t.Errorf("shape %s violates syncid.Violates at statement %d", s.name, at)
		}
		syncAt := -1
		for i, c := range s.classes() {
			if c == syncid.ClassSync {
				syncAt = i
			}
		}
		if syncAt < 0 || syncAt != len(s.steps)-2 {
			t.Errorf("shape %s: next_sync_id must be the last locking statement (followed only by the history insert)", s.name)
		}
	}
	if ok, _ := legal(wrongOrder.classes()); ok {
		t.Fatal("the wrong-order fixture must violate the contract")
	}
}

// pairWorkspace gives every pair and lane its own workspace, so the only contention is between the two sides of that pair.
func pairWorkspace(pair, lane int) string {
	return fmt.Sprintf("%08x-0000-4000-8000-%012x", pair+1, lane+1)
}

// bigPool is a draqen_app pool wide enough for every pair to run at once (two lanes of two transactions, each with a barrier poll).
func bigPool(ctx context.Context, t *testing.T, d *testkit.TestDB) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(d.DSN())
	if err != nil {
		t.Fatal("app DSN invalid")
	}
	cfg.MaxConns = 200 // 21 pairs x 2 lanes x (2 held transactions + 2 barrier polls) = 168: a starved poll would stall a lock holder into 55P03
	cfg.AfterConnect = func(ctx context.Context, cn *pgx.Conn) error { return testkit.CheckAppRole(ctx, cn) }
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("pool failed")
	}
	t.Cleanup(p.Close)
	return p
}

// Every unordered pair of the six shapes (21, including a shape against itself) runs concurrently as draqen_app under lock_timeout = 2s;
// all 21 pairs run at the same time for the whole interval. The order oracle (resource by resource) and the timed lock-timeout check come first.
func TestPairsNeverDeadlock(t *testing.T) {
	d := newFixture(t)
	t.Run("lock-order-by-resource", func(t *testing.T) { checkLockOrder(t, d) })
	t.Run("lock-timeout-is-two-seconds", func(t *testing.T) { checkLockTimeout(t, d) })
	ctx, cancel := context.WithTimeout(context.Background(), total(t)+5*time.Minute)
	defer cancel()
	pool := bigPool(ctx, t, d)
	type pairRun struct {
		name string
		st   *stats
	}
	var runs []pairRun
	var wg sync.WaitGroup
	for i := range shapes {
		for j := i; j < len(shapes); j++ {
			k := len(runs)
			wss := []string{pairWorkspace(k, 0), pairWorkspace(k, 1)}
			for _, w := range wss {
				seed(ctx, t, d.Pool(), w)
			}
			runs = append(runs, pairRun{shapes[i].name + " x " + shapes[j].name, &stats{}})
			wg.Add(1)
			go func(st *stats, a, b shape) {
				defer wg.Done()
				runPair(ctx, pool, st, a, b, wss, total(t), true)
			}(runs[k].st, shapes[i], shapes[j])
		}
	}
	wg.Wait()
	var iters, begun, committed, waits int64
	for _, r := range runs {
		st := r.st
		t.Logf("%-26s iterations=%d begun=%d committed=%d peer-blocked-waits=%d sync-waits=%d errors=%v", r.name, st.iterations.Load(), st.begun.Load(), st.committed.Load(), st.waits.Load(), st.syncWaits.Load(), st.errs)
		if st.failures() > 0 {
			t.Errorf("%s: deadlock or timeout or other error: %v", r.name, st.errs)
		}
		n := st.iterations.Load()
		if n == 0 || st.overlapped.Load() != n || st.syncWaits.Load() != n || st.begun.Load() != 2*n || st.committed.Load() != 2*n {
			t.Errorf("%s: vacuous or incomplete run (iterations %d, overlapped %d, sync waits %d, begun %d, committed %d)", r.name, n, st.overlapped.Load(), st.syncWaits.Load(), st.begun.Load(), st.committed.Load())
		}
		iters += n
		begun += st.begun.Load()
		committed += st.committed.Load()
		waits += st.waits.Load()
	}
	t.Logf("TOTAL pairs=%d iterations=%d begun=%d committed=%d peer-blocked-waits=%d", len(runs), iters, begun, committed, waits)
	if len(runs) != 21 || committed == 0 {
		t.Fatalf("expected 21 pairs and committed transactions, got %d and %d", len(runs), committed)
	}
}

// Self-test (mutation proof): the same harness must report the wrong lock order as a deadlock (40P01) or a lock timeout (55P03).
func TestWrongOrderIsCaught(t *testing.T) {
	d := newFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	seed(ctx, t, d.Pool(), ws1)
	st := &stats{}
	runPair(ctx, d.Pool(), st, shapes[0], wrongOrder, []string{ws1}, 30*time.Second, false)
	t.Logf("wrong order: iterations=%d begun=%d errors=%v", st.iterations.Load(), st.begun.Load(), st.errs)
	if st.errs["40P01"]+st.errs["55P03"] == 0 {
		t.Fatalf("the wrong order was not detected: %v", st.errs)
	}
	if st.begun.Load() == 0 {
		t.Fatal("no transactions ran")
	}
}
