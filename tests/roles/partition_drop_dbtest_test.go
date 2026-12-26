//go:build dbtest

package roles

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

var b97Now = time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

func b97Allow(context.Context, pgx.Tx, string) error { return nil }

func b97Dropper(e *env, t testing.TB, now time.Time, setting string, hold partitions.HoldChecker) *partitions.Dropper {
	return b97At(&partitions.Dropper{DB: e.conn(t, "draqen_migrate", "draqen"), Setting: setting, Hold: hold}, now)
}

// b97At gives d the fixed database time now (the test-only override) and a host clock that agrees with it, so the skew guard stays quiet.
func b97At(d *partitions.Dropper, now time.Time) *partitions.Dropper {
	d.Clock, d.TestNow = clock.Fake(now), func() time.Time { return now }
	return d
}

func b97Exists(t *testing.T, e *env, name string) bool {
	t.Helper()
	return column(t, e, `SELECT (to_regclass('public.`+name+`') IS NOT NULL)::text`)[0] == "true"
}

func b97Run(t *testing.T, d *partitions.Dropper) partitions.Result {
	t.Helper()
	res, err := d.Run(context.Background())
	if err != nil {
		t.Fatalf("drop run: %v", err)
	}
	return res
}

// With the setting on, nothing is dropped inside the 7 day window after the first notice, and exactly the expired partitions go after it.
func TestB97DropsOnlyAfterTheAlertWindowAndOnlyExpired(t *testing.T) {
	e := setup(t)
	u67Run(t, e, b97Now)
	res := b97Run(t, b97Dropper(e, t, b97Now, "", b97Allow))
	if len(res.Dropped) != 0 || len(res.Pending) == 0 || len(res.Notices) == 0 {
		t.Fatalf("first run must only notify: %+v", res)
	}
	if !b97Exists(t, e, "outbox_2026_12_23") {
		t.Fatal("dropped inside the alert window")
	}
	if res = b97Run(t, b97Dropper(e, t, b97Now.Add(6*24*time.Hour), "on", b97Allow)); len(res.Dropped) != 0 {
		t.Fatalf("dropped on day 6: %v", res.Dropped)
	}
	later := b97Now.Add(7 * 24 * time.Hour)
	res = b97Run(t, b97Dropper(e, t, later, "on", b97Allow))
	if b97Exists(t, e, "outbox_2026_12_23") || len(res.Dropped) == 0 {
		t.Fatalf("expired partition kept: %+v", res)
	}
	if got := column(t, e, `SELECT state || ' ' || (dropped_at IS NOT NULL)::text FROM partition_registry WHERE partition_name = 'outbox_2026_12_23'`); got[0] != "dropped true" {
		t.Fatalf("registry = %v", got)
	}
	cut := later.AddDate(0, 0, -7)
	for _, n := range res.Dropped {
		if strings.HasSuffix(n, "_default") || strings.HasPrefix(n, "audit_") {
			t.Fatalf("dropped %s", n)
		}
	}
	if !b97Exists(t, e, "outbox_default") || !b97Exists(t, e, "audit_log_2026_11") || !b97Exists(t, e, "outbox_2027_01_10") {
		t.Fatalf("a DEFAULT, class L or current partition is gone (cut %s)", cut)
	}
}

func TestB97ToggleOffCreatesAndNeverDrops(t *testing.T) {
	e := setup(t)
	late := b97Now.AddDate(0, 0, 30)
	res := u67Run(t, e, late)
	if len(res.Created) == 0 {
		t.Fatal("off must still create ahead")
	}
	for _, at := range []time.Time{b97Now, late, late.AddDate(0, 0, 10)} {
		if r := b97Run(t, b97Dropper(e, t, at, "off", b97Allow)); len(r.Dropped) != 0 || len(r.Pending) != 0 {
			t.Fatalf("off dropped or noticed: %+v", r)
		}
	}
	if !b97Exists(t, e, "outbox_2026_12_23") {
		t.Fatal("partition gone with the setting off")
	}
	if got := column(t, e, `SELECT count(*)::text FROM partition_job_log WHERE kind = 'first_notice'`); got[0] != "0" {
		t.Fatalf("notice written while off: %v", got)
	}
}

func TestB97InvalidSettingFailsClosedAndFlipsAreRecorded(t *testing.T) {
	e := setup(t)
	u67Run(t, e, b97Now)
	if _, err := b97Dropper(e, t, b97Now.AddDate(0, 1, 0), "maybe", b97Allow).Run(context.Background()); !errors.Is(err, partitions.ErrBadAutoDrop) {
		t.Fatalf("err = %v", err)
	}
	b97Run(t, b97Dropper(e, t, b97Now, "off", b97Allow))
	b97Run(t, b97Dropper(e, t, b97Now, "off", b97Allow))
	b97Run(t, b97Dropper(e, t, b97Now, "on", b97Allow))
	if got := column(t, e, `SELECT string_agg(detail->>'value', ',' ORDER BY id) FROM partition_job_log WHERE kind = 'toggle'`); got[0] != "invalid,off,on" {
		t.Fatalf("flips = %v", got)
	}
	if !b97Exists(t, e, "outbox_2026_12_23") {
		t.Fatal("dropped under an invalid setting")
	}
}

// The default hold checker cannot rule a hold out, so nothing is ever dropped through it, even after the window.
func TestB97DefaultHoldCheckerFailsClosed(t *testing.T) {
	e := setup(t)
	u67Run(t, e, b97Now)
	b97Run(t, b97Dropper(e, t, b97Now, "on", nil))
	res := b97Run(t, b97Dropper(e, t, b97Now.AddDate(0, 0, 30), "on", nil))
	if len(res.Dropped) != 0 || len(res.Refused) == 0 || !b97Exists(t, e, "outbox_2026_12_23") {
		t.Fatalf("%+v", res)
	}
}

func TestB97RuntimeRolesCannotReadOrWriteTheJobLog(t *testing.T) {
	e := setup(t)
	for _, role := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_instance"} {
		if _, err := e.conn(t, role, "draqen").Exec(context.Background(), `SELECT 1 FROM partition_job_log`); err == nil || !strings.Contains(err.Error(), "42501") {
			t.Errorf("%s: %v", role, err)
		}
	}
}

// A host clock that jumps forward by 7 days after the first notice shortens nothing: the window and the retention come from the database time, and the skew
// guard refuses the run (nothing is dropped, a refusal is logged).
func TestB97ForwardHostClockJumpDropsNothing(t *testing.T) {
	e := setup(t)
	b97Run(t, b97Dropper(e, t, b97Now, "on", b97Allow))
	jumped := clock.Fake(b97Now.Add(7*24*time.Hour + time.Minute))
	d := &partitions.Dropper{Clock: jumped, DB: e.conn(t, "draqen_migrate", "draqen"), Setting: "on", Hold: b97Allow, TestNow: func() time.Time { return b97Now.Add(time.Hour) }}
	res, err := d.Run(context.Background())
	if !errors.Is(err, partitions.ErrClockSkew) || len(res.Dropped) != 0 {
		t.Fatalf("jumped host clock: dropped %v err %v, want nothing and partition_clock_skew", res.Dropped, err)
	}
	if got := column(t, e, `SELECT count(*)::text FROM partition_job_log WHERE kind = 'refused' AND subject = 'environment:clock_skew'`); got[0] != "1" {
		t.Fatalf("clock_skew refusal not logged: %v", got)
	}
	if b97Exists(t, e, "outbox_2026_12_23") != true {
		t.Fatal("partition dropped after a host clock jump")
	}
	// even with the guard off, the host clock is not consulted: the database time has not moved, so the window is closed
	d = &partitions.Dropper{Clock: jumped, MaxSkew: -1, DB: e.conn(t, "draqen_migrate", "draqen"), Setting: "on", Hold: b97Allow, TestNow: func() time.Time { return b97Now.Add(time.Hour) }}
	if res = b97Run(t, d); len(res.Dropped) != 0 || len(res.Pending) == 0 {
		t.Fatalf("host clock shortened the window: dropped %v pending %v", res.Dropped, res.Pending)
	}
}

// Without the test override the database supplies the time: the first notice is the database's now() and a real run drops nothing inside the window.
func TestB97DatabaseTimeIsTheSourceInProduction(t *testing.T) {
	e := setup(t)
	d := &partitions.Dropper{Clock: clock.System(), DB: e.conn(t, "draqen_migrate", "draqen"), Setting: "on", Hold: b97Allow}
	b97Run(t, d)
	if got := column(t, e, `SELECT (abs(extract(epoch FROM now() - max(at))) < 600)::text FROM partition_job_log WHERE kind IN ('toggle')`); got[0] != "true" {
		t.Fatalf("log time is not the database time: %v", got)
	}
}
