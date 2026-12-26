//go:build dbtest

package roles

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// A host clock that jumps forward by 7 days after the first notice shortens nothing: the window and the retention come from the database time, and the skew
// guard refuses the run (nothing is dropped, a refusal is logged). The jump is a host Clock only: the Dropper has no other time input.
func TestB97ForwardHostClockJumpDropsNothing(t *testing.T) {
	e := setup(t)
	daily, monthly, _ := b97Seed(t, e)
	b97Run(t, b97Dropper(e, t, "on", b97Allow))
	b97Backdate(t, e, 6*24*time.Hour) // the notice is 6 days old on the database clock
	jumped := clock.Fake(time.Now().UTC().Add(2*24*time.Hour + time.Minute))
	d := &partitions.Dropper{Clock: jumped, DB: e.conn(t, "draqen_migrate", "draqen"), Setting: "on", Hold: b97Allow}
	res, err := d.Run(context.Background())
	if !errors.Is(err, partitions.ErrClockSkew) || len(res.Dropped) != 0 {
		t.Fatalf("jumped host clock: dropped %v err %v, want nothing and partition_clock_skew", res.Dropped, err)
	}
	if got := column(t, e, `SELECT count(*)::text FROM partition_job_log WHERE kind = 'refused' AND subject = 'environment:clock_skew'`); got[0] != "1" {
		t.Fatalf("clock_skew refusal not logged: %v", got)
	}
	if !b97Exists(t, e, daily) || !b97Exists(t, e, monthly) {
		t.Fatal("partition dropped after a host clock jump")
	}
	// the same run with an honest clock: the window is still closed (6 days of the database clock), so the jump did not shorten anything
	if res = b97Run(t, b97Dropper(e, t, "on", b97Allow)); len(res.Dropped) != 0 || len(res.Pending) == 0 {
		t.Fatalf("window shortened: dropped %v pending %v", res.Dropped, res.Pending)
	}
}

// A host clock a few minutes off is inside the guard and changes nothing.
func TestB97SmallHostSkewIsAccepted(t *testing.T) {
	e := setup(t)
	b97Seed(t, e)
	d := &partitions.Dropper{Clock: clock.Fake(time.Now().UTC().Add(-time.Minute)), DB: e.conn(t, "draqen_migrate", "draqen"), Setting: "on", Hold: b97Allow}
	b97Run(t, d)
}

// The time of the log is the database time.
func TestB97DatabaseTimeIsTheSource(t *testing.T) {
	e := setup(t)
	b97Run(t, b97Dropper(e, t, "on", b97Allow))
	if got := column(t, e, `SELECT (abs(extract(epoch FROM now() - max(at))) < 600)::text FROM partition_job_log WHERE kind = 'toggle'`); got[0] != "true" {
		t.Fatalf("log time is not the database time: %v", got)
	}
}
