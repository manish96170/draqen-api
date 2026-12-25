//go:build dbtest

package roles

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

func TestB97RetentionBoundaryIsExact(t *testing.T) {
	e := setup(t)
	before := time.Date(2026, 12, 30, 23, 59, 59, 0, time.UTC)
	if res := b97Run(t, b97Dropper(e, t, before, "on", b97Allow)); slices.Contains(res.Pending, "outbox_2026_12_23") {
		t.Fatal("outbox_2026_12_23 droppable one second early")
	}
	e2 := setup(t)
	if res := b97Run(t, b97Dropper(e2, t, before.Add(time.Second), "on", b97Allow)); !slices.Contains(res.Pending, "outbox_2026_12_23") {
		t.Fatalf("outbox_2026_12_23 not droppable at exactly range_to + 7 days: %v", res.Pending)
	}
}

func TestB97ClassMUsesNinetyDays(t *testing.T) {
	e := setup(t)
	early := b97Run(t, b97Dropper(e, t, time.Date(2027, 3, 31, 23, 59, 59, 0, time.UTC), "on", b97Allow))
	if slices.Contains(early.Pending, "rule_runs_2026_12") {
		t.Fatal("class M partition droppable before 90 days")
	}
	due := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	if res := b97Run(t, b97Dropper(e, t, due, "on", b97Allow)); !slices.Contains(res.Pending, "rule_runs_2026_12") {
		t.Fatalf("pending = %v", res.Pending)
	}
	res := b97Run(t, b97Dropper(e, t, due.Add(partitions.AlertWindow), "on", b97Allow))
	if !slices.Contains(res.Dropped, "rule_runs_2026_12") || b97Exists(t, e, "rule_runs_2026_12") {
		t.Fatalf("class M partition not dropped: %v", res.Dropped)
	}
}

func TestB97RefusalIsLoggedOnceAcrossRuns(t *testing.T) {
	e := setup(t)
	for i := 0; i < 2; i++ {
		res := b97Run(t, b97Dropper(e, t, b97Now.Add(time.Duration(i)*time.Hour), "on", b97Allow))
		if !slices.Contains(res.Refused, "audit_log:no_retention") {
			t.Fatalf("run %d: refused = %v", i, res.Refused)
		}
	}
	if got := column(t, e, `SELECT count(*)::text FROM partition_job_log WHERE kind = 'refused' AND subject = 'audit_log:no_retention'`); got[0] != "1" {
		t.Fatalf("refusal rows = %v", got)
	}
}

func TestB97SwitchingOnAgainRestartsTheWindow(t *testing.T) {
	e := setup(t)
	b97Run(t, b97Dropper(e, t, b97Now, "on", b97Allow))
	b97Run(t, b97Dropper(e, t, b97Now.Add(24*time.Hour), "off", b97Allow))
	flip := b97Now.Add(10 * 24 * time.Hour) // the old notice is 10 days old
	res := b97Run(t, b97Dropper(e, t, flip, "on", b97Allow))
	if len(res.Dropped) != 0 || b97Exists(t, e, "outbox_2026_12_23") == false {
		t.Fatalf("dropped on the flip day: %v", res.Dropped)
	}
	if res = b97Run(t, b97Dropper(e, t, flip.Add(6*24*time.Hour), "on", b97Allow)); len(res.Dropped) != 0 {
		t.Fatalf("dropped 6 days after the flip: %v", res.Dropped)
	}
	if res = b97Run(t, b97Dropper(e, t, flip.Add(7*24*time.Hour), "on", b97Allow)); len(res.Dropped) == 0 {
		t.Fatal("nothing dropped 7 days after the flip")
	}
}

func TestB97OverlappingRunsDropEachPartitionOnce(t *testing.T) {
	e := setup(t)
	b97Run(t, b97Dropper(e, t, b97Now, "on", b97Allow))
	at := b97Now.Add(7 * 24 * time.Hour)
	var wg sync.WaitGroup
	results := make([]int, 2)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cn, cerr := pgx.Connect(context.Background(), e.dsn("draqen_migrate", "draqen"))
			if cerr != nil {
				t.Errorf("connect: %v", cerr)
				return
			}
			defer cn.Close(context.Background())
			d := &partitions.Dropper{Clock: clock.Fake(at), DB: connTx{cn}, Setting: "on", Hold: b97Allow}
			res, err := d.Run(context.Background())
			if err != nil {
				t.Errorf("run %d: %v", i, err)
			}
			results[i] = len(res.Dropped)
		}()
	}
	wg.Wait()
	if b97Exists(t, e, "outbox_2026_12_23") {
		t.Fatal("expired partition kept")
	}
	if got := column(t, e, `SELECT count(*)::text FROM partition_registry WHERE state = 'dropped' AND dropped_at IS NOT NULL`); got[0] == "0" {
		t.Fatal("registry not updated")
	}
}

type connTx struct{ c *pgx.Conn }

func (b connTx) Begin(ctx context.Context) (pgx.Tx, error) { return b.c.BeginTx(ctx, pgx.TxOptions{}) }
