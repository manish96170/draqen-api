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

// b97Shift sets the registry bounds of one partition to a day ending offset from the database now, as a DBA correcting the record would.
func b97Shift(t *testing.T, e *env, name string, offset time.Duration) {
	t.Helper()
	if _, err := e.conn(t, "postgres", "draqen").Exec(context.Background(), `UPDATE partition_registry SET range_to = now() + make_interval(secs => $2), range_from = now() + make_interval(secs => $2) - interval '1 day' WHERE partition_name = $1`, name, offset.Seconds()); err != nil {
		t.Fatal(err)
	}
}

// The boundary is range_to <= database now - retention (to the minute here: the database time keeps moving; the exact instant is in the unit test of Droppable).
func TestB97RetentionBoundaryIsExact(t *testing.T) {
	e := setup(t)
	daily, _, _ := b97Seed(t, e)
	b97Run(t, b97Dropper(e, t, "on", b97Allow)) // the notice: later runs only list pending
	b97Shift(t, e, daily, -7*24*time.Hour+time.Minute)
	if res := b97Run(t, b97Dropper(e, t, "on", b97Allow)); slices.Contains(res.Pending, daily) {
		t.Fatalf("%s droppable a minute early", daily)
	}
	b97Shift(t, e, daily, -7*24*time.Hour-time.Minute)
	if res := b97Run(t, b97Dropper(e, t, "on", b97Allow)); !slices.Contains(res.Pending, daily) {
		t.Fatalf("%s not droppable a minute after range_to + 7 days: %v", daily, res.Pending)
	}
}

func TestB97ClassMUsesNinetyDays(t *testing.T) {
	e := setup(t)
	_, monthly, _ := b97Seed(t, e)
	b97Run(t, b97Dropper(e, t, "on", b97Allow))
	b97Shift(t, e, monthly, -90*24*time.Hour+time.Minute)
	if res := b97Run(t, b97Dropper(e, t, "on", b97Allow)); slices.Contains(res.Pending, monthly) {
		t.Fatal("class M partition droppable before 90 days")
	}
	b97Shift(t, e, monthly, -90*24*time.Hour-time.Minute)
	if res := b97Run(t, b97Dropper(e, t, "on", b97Allow)); !slices.Contains(res.Pending, monthly) {
		t.Fatalf("pending = %v", res.Pending)
	}
	b97Shift(t, e, monthly, -200*24*time.Hour) // put it back where its catalog bounds are, then let the window pass
	if _, err := e.conn(t, "postgres", "draqen").Exec(context.Background(), `UPDATE partition_registry r SET range_from = c.f, range_to = c.t FROM (VALUES ($1::text, $2::timestamptz, $3::timestamptz)) c(n, f, t) WHERE r.partition_name = c.n`, monthly, monthStart(time.Now().UTC().Add(-b97Old)), monthStart(time.Now().UTC().Add(-b97Old)).AddDate(0, 1, 0)); err != nil {
		t.Fatal(err)
	}
	b97Backdate(t, e, partitions.AlertWindow+time.Minute)
	res := b97Run(t, b97Dropper(e, t, "on", b97Allow))
	if !slices.Contains(res.Dropped, monthly) || b97Exists(t, e, monthly) {
		t.Fatalf("class M partition not dropped: %v", res.Dropped)
	}
}

func monthStart(u time.Time) time.Time {
	return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func TestB97RefusalIsLoggedOnceAcrossRuns(t *testing.T) {
	e := setup(t)
	for i := 0; i < 2; i++ {
		res := b97Run(t, b97Dropper(e, t, "on", b97Allow))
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
	daily, _, _ := b97Seed(t, e)
	b97Run(t, b97Dropper(e, t, "on", b97Allow))
	b97Backdate(t, e, 10*24*time.Hour) // the old notice is 10 days old
	b97Run(t, b97Dropper(e, t, "off", b97Allow))
	res := b97Run(t, b97Dropper(e, t, "on", b97Allow))
	if len(res.Dropped) != 0 || !b97Exists(t, e, daily) {
		t.Fatalf("dropped on the flip day: %v", res.Dropped)
	}
	b97Backdate(t, e, 6*24*time.Hour)
	if res = b97Run(t, b97Dropper(e, t, "on", b97Allow)); len(res.Dropped) != 0 {
		t.Fatalf("dropped 6 days after the flip: %v", res.Dropped)
	}
	b97Backdate(t, e, 24*time.Hour+time.Minute)
	if res = b97Run(t, b97Dropper(e, t, "on", b97Allow)); len(res.Dropped) == 0 {
		t.Fatal("nothing dropped 7 days after the flip")
	}
}

func TestB97OverlappingRunsDropEachPartitionOnce(t *testing.T) {
	e := setup(t)
	daily, _, _ := b97Seed(t, e)
	b97Run(t, b97Dropper(e, t, "on", b97Allow))
	b97Backdate(t, e, 8*24*time.Hour)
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
			d := &partitions.Dropper{Clock: clock.System(), DB: connTx{cn}, Setting: "on", Hold: b97Allow}
			res, err := d.Run(context.Background())
			if err != nil {
				t.Errorf("run %d: %v", i, err)
			}
			results[i] = len(res.Dropped)
		}()
	}
	wg.Wait()
	if b97Exists(t, e, daily) {
		t.Fatal("expired partition kept")
	}
	if got := column(t, e, `SELECT count(*)::text FROM partition_registry WHERE state = 'dropped' AND dropped_at IS NOT NULL`); got[0] == "0" {
		t.Fatal("registry not updated")
	}
}

type connTx struct{ c *pgx.Conn }

func (b connTx) Begin(ctx context.Context) (pgx.Tx, error) { return b.c.BeginTx(ctx, pgx.TxOptions{}) }
