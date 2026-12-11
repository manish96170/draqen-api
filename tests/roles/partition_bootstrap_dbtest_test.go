//go:build dbtest

package roles

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// u67BootTable registers a table that has only its DEFAULT partition (rule H), as the owner; period "" leaves the column NULL (monthly).
func u67BootTable(t *testing.T, e *env, parent, period string) {
	t.Helper()
	p := "NULL"
	if period != "" {
		p = "'" + period + "'"
	}
	owner := e.conn(t, "draqen_migrate", "draqen")
	for _, q := range []string{
		fmt.Sprintf(`CREATE TABLE %s (id uuid NOT NULL, created_at timestamptz NOT NULL) PARTITION BY RANGE (created_at)`, parent),
		fmt.Sprintf(`ALTER TABLE %s ENABLE ROW LEVEL SECURITY`, parent),
		fmt.Sprintf(`CREATE TABLE %s_default PARTITION OF %s DEFAULT`, parent, parent),
		fmt.Sprintf(`ALTER TABLE %s_default ENABLE ROW LEVEL SECURITY`, parent),
		fmt.Sprintf(`ALTER TABLE %s_default FORCE ROW LEVEL SECURITY`, parent),
		fmt.Sprintf(`GRANT SELECT, INSERT ON %s TO draqen_app`, parent),
		fmt.Sprintf(`INSERT INTO partition_gate (parent_table, default_rows) VALUES ('%s', 0)`, parent),
		fmt.Sprintf(`INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to, period) VALUES ('%s_default', '%s', 'L', '-infinity', 'infinity', %s)`, parent, parent, p),
	} {
		if _, err := owner.Exec(context.Background(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func u67Made(res partitions.Result, prefix string) []string {
	var out []string
	for _, n := range res.Created {
		if strings.HasPrefix(n, prefix) {
			out = append(out, n)
		}
	}
	return out
}

func TestU67DefaultOnlyTableGetsCurrentAndNextAndRerunIsQuiet(t *testing.T) {
	e := setup(t)
	u67BootTable(t, e, "zz_boot", "")
	res := u67Run(t, e, u67Now)
	want := "[zz_boot_2026_12 zz_boot_2027_01 zz_boot_2027_02 zz_boot_2027_03]"
	if got := fmt.Sprint(u67Made(res, "zz_boot_")); got != want {
		t.Fatalf("created %s, want %s", got, want)
	}
	for _, rel := range []string{"zz_boot_2026_12", "zz_boot_2027_03"} {
		if !u67Forced(t, e, rel) {
			t.Errorf("%s lacks ENABLE or FORCE ROW LEVEL SECURITY", rel)
		}
		if got := column(t, e, `SELECT has_table_privilege('draqen_app', $1, 'INSERT')::text`, "public."+rel); got[0] != "true" {
			t.Errorf("%s did not get the grants of the parent", rel)
		}
	}
	if got := column(t, e, `SELECT count(*)::text FROM partition_registry WHERE parent_table = 'zz_boot' AND state = 'attached' AND range_to < 'infinity'`); got[0] != "4" {
		t.Fatalf("registry rows = %v", got)
	}
	// the base tables with DEFAULT only are bootstrapped the same way
	if n := column(t, e, `SELECT coalesce(to_regclass('issue_events_2026_12')::text, '')`); n[0] == "" {
		t.Fatal("issue_events has no current month")
	}
	if again := u67Run(t, e, u67Now); len(again.Created) != 0 {
		t.Fatalf("a rerun created %v", again.Created)
	}
}

func TestU67DefaultOnlyMonthRolloverAndDailyClass(t *testing.T) {
	e := setup(t)
	u67BootTable(t, e, "zz_boot", "month")
	u67BootTable(t, e, "zz_day", "day")
	eve := time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC)
	res := u67Run(t, e, eve)
	if got := fmt.Sprint(u67Made(res, "zz_boot_")); got != "[zz_boot_2026_12 zz_boot_2027_01 zz_boot_2027_02 zz_boot_2027_03]" {
		t.Fatalf("monthly at the year end: %s", got)
	}
	days := u67Made(res, "zz_day_")
	if len(days) != 31 || days[0] != "zz_day_2026_12_31" || days[1] != "zz_day_2027_01_01" || days[30] != "zz_day_2027_01_30" {
		t.Fatalf("daily at the year end: %d %v", len(days), days)
	}
	next := u67Run(t, e, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if got, d := fmt.Sprint(u67Made(next, "zz_boot_")), fmt.Sprint(u67Made(next, "zz_day_")); got != "[zz_boot_2027_04]" || d != "[zz_day_2027_01_31]" {
		t.Fatalf("after the rollover: %s %s", got, d)
	}
	if got := column(t, e, `SELECT count(*)::text FROM partition_registry WHERE parent_table = 'zz_day' AND range_to < 'infinity'`); got[0] != "32" {
		t.Fatalf("daily registry rows = %v", got)
	}
}

func TestU67DefaultOnlyWithRowsInTheRangeFailsLoudAndLosesNothing(t *testing.T) {
	e := setup(t)
	u67BootTable(t, e, "zz_boot", "month")
	su := e.conn(t, "postgres", "draqen")
	for _, at := range []time.Time{time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)} {
		if _, err := su.Exec(context.Background(), `INSERT INTO zz_boot (id, created_at) VALUES (gen_random_uuid(), $1)`, at); err != nil {
			t.Fatal(err)
		}
	}
	res, err := u67Creator(e, t, "draqen_migrate", u67Now).Run(context.Background())
	if !errors.Is(err, partitions.ErrDefaultHasRows) {
		t.Fatalf("err = %v, want partition_default_has_rows", err)
	}
	if got := u67Made(res, "zz_boot_"); len(got) != 0 {
		t.Fatalf("created %v although the DEFAULT partition holds rows of the range", got)
	}
	if got := column(t, e, `SELECT count(*)::text FROM zz_boot_default`); got[0] != "2" {
		t.Fatalf("rows in DEFAULT = %v, want both kept", got)
	}
	if got := column(t, e, `SELECT count(*)::text FROM partition_registry WHERE parent_table = 'zz_boot' AND range_to < 'infinity'`); got[0] != "0" {
		t.Fatalf("registry rows = %v after a refused create", got)
	}
	moved, err := u67Creator(e, t, "draqen_migrate", u67Now).Rehome(context.Background(), "zz_boot")
	if err != nil || moved.Moved != 2 {
		t.Fatalf("rehome: %+v %v", moved, err)
	}
	if res = u67Run(t, e, u67Now); len(u67Made(res, "zz_boot_")) != 3 {
		t.Fatalf("after the rehome the creator made %v", res.Created)
	}
	if got := column(t, e, `SELECT count(*)::text FROM zz_boot`); got[0] != "2" {
		t.Fatalf("rows after = %v", got)
	}
}

func TestU67DefaultOnlyTablesAreLoadedAfterTheBoundedOnes(t *testing.T) {
	e := setup(t)
	u67BootTable(t, e, "zz_day", "day")
	tx, err := e.conn(t, "draqen_migrate", "draqen").Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	got, err := partitions.Load(context.Background(), tx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tb := range got[8:] {
		names = append(names, fmt.Sprintf("%s/%s/%s", tb.Parent, tb.Class, tb.Period))
	}
	want := "[daily_issue_level_counts/L/month daily_issue_stats/L/month daily_time_stats/L/month dashboard_schedule_runs/M/month doc_updates/S/month issue_events/L/month " +
		"kb_search_log/S/month planning_events/L/month sla_stats_daily/L/month zz_day/L/day]"
	if fmt.Sprint(names) != want {
		t.Fatalf("DEFAULT-only tables = %v", names)
	}
}
