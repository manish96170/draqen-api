//go:build dbtest

package roles

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// The drop job has no clock input that can change a decision: it reads the database time. These tests therefore run on the real database time and move the data,
// as a DBA would with plain SQL: they create partitions in the past with the creator (the creator takes an injected clock) and shift partition_job_log or the
// registry bounds. Nothing here sets a time on the Dropper; the host clock only has to agree with the database within the skew guard.

func b97Allow(context.Context, pgx.Tx, string) error { return nil }

func b97Dropper(e *env, t testing.TB, setting string, hold partitions.HoldChecker) *partitions.Dropper {
	return &partitions.Dropper{Clock: clock.System(), DB: e.conn(t, "draqen_migrate", "draqen"), Setting: setting, Hold: hold}
}

// b97Old is how far back the test partitions are created: every daily one is older than its 7 day retention and every monthly one older than 90 days.
const b97Old = 200 * 24 * time.Hour

// b97Seed creates partitions b97Old in the past and the ones ahead of today, and returns the names of one expired daily (outbox), one expired monthly (class M)
// and one current partition.
func b97Seed(t *testing.T, e *env) (daily, monthly, current string) {
	t.Helper()
	now := time.Now().UTC()
	old := now.Add(-b97Old)
	u67Run(t, e, old)
	u67Run(t, e, now)
	return "outbox_" + old.Format("2006_01_02"), "rule_runs_" + old.Format("2006_01"), "outbox_" + now.Format("2006_01_02")
}

// b97Backdate moves every record of partition_job_log back by d, the effect of the real time passing.
func b97Backdate(t *testing.T, e *env, d time.Duration) {
	t.Helper()
	if _, err := e.conn(t, "postgres", "draqen").Exec(context.Background(), `UPDATE partition_job_log SET at = at - make_interval(secs => $1)`, d.Seconds()); err != nil {
		t.Fatal(err)
	}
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
	daily, _, current := b97Seed(t, e)
	res := b97Run(t, b97Dropper(e, t, "", b97Allow))
	if len(res.Dropped) != 0 || len(res.Pending) == 0 || len(res.Notices) == 0 {
		t.Fatalf("first run must only notify: %+v", res)
	}
	if !b97Exists(t, e, daily) {
		t.Fatal("dropped inside the alert window")
	}
	b97Backdate(t, e, 6*24*time.Hour)
	if res = b97Run(t, b97Dropper(e, t, "on", b97Allow)); len(res.Dropped) != 0 {
		t.Fatalf("dropped on day 6: %v", res.Dropped)
	}
	b97Backdate(t, e, 24*time.Hour+time.Minute)
	res = b97Run(t, b97Dropper(e, t, "on", b97Allow))
	if b97Exists(t, e, daily) || !slices.Contains(res.Dropped, daily) {
		t.Fatalf("expired partition kept: %+v", res)
	}
	if got := column(t, e, `SELECT state || ' ' || (dropped_at IS NOT NULL)::text FROM partition_registry WHERE partition_name = '`+daily+`'`); got[0] != "dropped true" {
		t.Fatalf("registry = %v", got)
	}
	if got := column(t, e, `SELECT (abs(extract(epoch FROM now() - dropped_at)) < 600)::text FROM partition_registry WHERE partition_name = '`+daily+`'`); got[0] != "true" {
		t.Fatalf("dropped_at is not the database time: %v", got)
	}
	for _, n := range res.Dropped {
		if strings.HasSuffix(n, "_default") || strings.HasPrefix(n, "audit_") {
			t.Fatalf("dropped %s", n)
		}
	}
	if !b97Exists(t, e, "outbox_default") || !b97Exists(t, e, "audit_log_2026_11") || !b97Exists(t, e, current) {
		t.Fatal("a DEFAULT, class L or current partition is gone")
	}
}

func TestB97ToggleOffCreatesAndNeverDrops(t *testing.T) {
	e := setup(t)
	daily, _, _ := b97Seed(t, e)
	res := u67Run(t, e, time.Now().UTC().AddDate(0, 0, 40))
	if len(res.Created) == 0 {
		t.Fatal("off must still create ahead")
	}
	for i := 0; i < 3; i++ {
		if r := b97Run(t, b97Dropper(e, t, "off", b97Allow)); len(r.Dropped) != 0 || len(r.Pending) != 0 {
			t.Fatalf("off dropped or noticed: %+v", r)
		}
		b97Backdate(t, e, 10*24*time.Hour)
	}
	if !b97Exists(t, e, daily) {
		t.Fatal("partition gone with the setting off")
	}
	if got := column(t, e, `SELECT count(*)::text FROM partition_job_log WHERE kind = 'first_notice'`); got[0] != "0" {
		t.Fatalf("notice written while off: %v", got)
	}
}

func TestB97InvalidSettingFailsClosedAndFlipsAreRecorded(t *testing.T) {
	e := setup(t)
	daily, _, _ := b97Seed(t, e)
	if _, err := b97Dropper(e, t, "maybe", b97Allow).Run(context.Background()); !errors.Is(err, partitions.ErrBadAutoDrop) {
		t.Fatalf("err = %v", err)
	}
	b97Run(t, b97Dropper(e, t, "off", b97Allow))
	b97Run(t, b97Dropper(e, t, "off", b97Allow))
	b97Run(t, b97Dropper(e, t, "on", b97Allow))
	if got := column(t, e, `SELECT string_agg(detail->>'value', ',' ORDER BY id) FROM partition_job_log WHERE kind = 'toggle'`); got[0] != "invalid,off,on" {
		t.Fatalf("flips = %v", got)
	}
	if !b97Exists(t, e, daily) {
		t.Fatal("dropped under an invalid setting")
	}
}

// The default hold checker cannot rule a hold out, so nothing is ever dropped through it, even after the window.
func TestB97DefaultHoldCheckerFailsClosed(t *testing.T) {
	e := setup(t)
	daily, _, _ := b97Seed(t, e)
	b97Run(t, b97Dropper(e, t, "on", nil))
	b97Backdate(t, e, 30*24*time.Hour)
	res := b97Run(t, b97Dropper(e, t, "on", nil))
	if len(res.Dropped) != 0 || len(res.Refused) == 0 || !b97Exists(t, e, daily) {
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
