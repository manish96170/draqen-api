//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

const u67Parents = `('outbox', 'consumer_inbox', 'change_log', 'audit_log', 'audit_payloads')`

func TestU67ClassesAreReadFromTheRegistry(t *testing.T) {
	e := setup(t)
	tx, err := e.conn(t, "draqen_migrate", "draqen").Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	got, err := partitions.Load(context.Background(), tx)
	if err != nil {
		t.Fatal(err)
	}
	want := []partitions.Table{{Parent: "audit_log", Class: "L", Period: "month"}, {Parent: "audit_payloads", Class: "L", Period: "month"},
		{Parent: "change_log", Class: "S", Period: "month"}, {Parent: "consumer_inbox", Class: "S", Period: "day"},
		{Parent: "integration_event_receipts", Class: "M", Period: "month"}, {Parent: "outbox", Class: "S", Period: "day"}, {Parent: "rule_run_actions", Class: "M", Period: "month"}, {Parent: "rule_runs", Class: "M", Period: "month"}}
	if len(got) < len(want) || fmt.Sprint(got[:len(want)]) != fmt.Sprint(want) { // the DEFAULT-only tables follow (partition_bootstrap_dbtest_test.go)
		t.Fatalf("registry tables = %v, want %v", got, want)
	}
}

func TestU67HorizonIsExactlyThirtyDaysAndRerunIsIdempotent(t *testing.T) {
	e := setup(t)
	res := u67Run(t, e, u67Now)
	// outbox, consumer_inbox: 16 days each; 6 monthly tables: 2027-03; 9 DEFAULT-only monthly tables: 4 months each
	if len(res.Created) != 74 || res.Truncated {
		t.Fatalf("created %d: %v", len(res.Created), res.Created)
	}
	last := column(t, e, `SELECT max(range_to)::text FROM partition_registry WHERE parent_table = 'outbox' AND range_to < 'infinity'`)
	if last[0] != "2027-01-09 00:00:00+00" && !strings.HasPrefix(last[0], "2027-01-09 ") {
		t.Fatalf("outbox is covered up to %s, want the end of 2027-01-08 (the day of now + 30 days)", last[0])
	}
	if n := column(t, e, `SELECT coalesce(to_regclass('outbox_2027_01_09')::text, '')`); n[0] != "" {
		t.Fatalf("the day after the horizon exists: %v", n)
	}
	if n := column(t, e, `SELECT coalesce(to_regclass('outbox_2027_01_08')::text, '')`); n[0] == "" {
		t.Fatal("the horizon day is missing")
	}
	before := column(t, e, `SELECT count(*)::text FROM partition_registry`)
	again := u67Run(t, e, u67Now)
	if len(again.Created) != 0 || again.Truncated || again.Existing == 0 || column(t, e, `SELECT count(*)::text FROM partition_registry`)[0] != before[0] {
		t.Fatalf("a rerun created %v (existing %d)", again.Created, again.Existing)
	}
	if got := column(t, e, `SELECT DISTINCT class FROM partition_registry WHERE partition_name = 'change_log_2027_03'`); len(got) != 1 || got[0] != "S" {
		t.Fatalf("the class of a created partition is not the table's: %v", got)
	}
}

func TestU67BoundsAreExact(t *testing.T) {
	e := setup(t)
	u67Run(t, e, u67Now)
	for at, want := range map[time.Time]string{
		time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC):            "outbox_2026_12_24",
		time.Date(2026, 12, 24, 23, 59, 59, 999999000, time.UTC): "outbox_2026_12_24",
		time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC):            "outbox_2026_12_25",
		time.Date(2027, 1, 8, 23, 59, 59, 999999000, time.UTC):   "outbox_2027_01_08",
	} {
		if err := u67Insert(e, t, at); err != nil {
			t.Fatal(err)
		}
		if got := u67Home(t, e, at); got != want {
			t.Errorf("%v sits in %s, want %s", at, got, want)
		}
	}
	if err := u67Insert(e, t, time.Date(2027, 1, 9, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if got := u67Home(t, e, time.Date(2027, 1, 9, 0, 0, 0, 0, time.UTC)); got != "outbox_default" {
		t.Errorf("the first instant after the horizon sits in %s", got)
	}
}

func TestU67EveryCreatedPartitionIsForcedAndGrantedLikeItsParent(t *testing.T) {
	e := setup(t)
	u67Run(t, e, u67Now)
	bad := column(t, e, `SELECT c.relname FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_class p ON p.oid = i.inhparent
	  WHERE p.relname IN `+u67Parents+` AND (NOT c.relrowsecurity OR NOT c.relforcerowsecurity OR EXISTS (SELECT 1 FROM pg_policy WHERE polrelid = c.oid))`)
	if len(bad) > 0 {
		t.Fatalf("partitions without ENABLE and FORCE ROW LEVEL SECURITY or with a policy of their own: %v", bad)
	}
	if n := column(t, e, `SELECT count(*)::text FROM pg_class WHERE relname IN ('outbox_2027_01_08', 'change_log_2027_03', 'audit_payloads_2027_03')`); n[0] != "3" {
		t.Fatalf("expected created partitions are missing: %v", n)
	}
	if d := partitionDiffs(t, e); len(d) > 0 {
		t.Fatalf("grants of the created partitions differ from their parents: %v", d)
	}
	acl := column(t, e, `SELECT (SELECT string_agg(a::text, ',' ORDER BY a::text) FROM unnest(c.relacl) a)||'|'||(SELECT count(*)::text FROM pg_attribute WHERE attrelid = c.oid AND attacl IS NOT NULL) FROM pg_class c WHERE relname IN ('outbox', 'outbox_2027_01_08')`)
	if len(acl) != 2 || strings.Count(acl[0], "|") != 1 || acl[0] == "|0" {
		t.Fatalf("the parent carries no ACL, the test proves nothing: %v", acl)
	}
}

func TestU67RuntimeRolesCannotCreatePartitions(t *testing.T) {
	e := setup(t)
	for _, role := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting"} {
		_, err := e.conn(t, role, "draqen").Exec(context.Background(), `CREATE TABLE outbox_2027_06_01 PARTITION OF outbox FOR VALUES FROM ('2027-06-01 00:00:00+00') TO ('2027-06-02 00:00:00+00')`)
		if err == nil || !strings.Contains(err.Error(), "42501") && !strings.Contains(err.Error(), "must be owner") && !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("%s: %v", role, err)
		}
		if res, err := u67Creator(e, t, role, u67Now).Run(context.Background()); err == nil && len(res.Created) > 0 {
			t.Errorf("%s created %v", role, res.Created)
		}
	}
	if n := column(t, e, `SELECT count(*)::text FROM pg_class WHERE relname = 'outbox_2026_12_24'`); n[0] != "0" {
		t.Fatalf("a runtime role created a partition: %v", n)
	}
}

func TestU67ConcurrentRunsCreateEachPartitionOnce(t *testing.T) {
	e := setup(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	made := map[string]int{}
	for i := 0; i < 4; i++ {
		c, err := pgx.Connect(context.Background(), e.dsn("draqen_migrate", "draqen"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close(context.Background()) }()
		cr := u67Creator(e, t, "draqen_migrate", u67Now)
		cr.DB = c
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := cr.Run(context.Background())
			if err != nil {
				t.Errorf("concurrent run: %v", err)
			}
			mu.Lock()
			for _, n := range res.Created {
				made[n]++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if len(made) != 74 {
		t.Fatalf("created %d distinct partitions, want 74", len(made))
	}
	for n, c := range made {
		if c != 1 {
			t.Errorf("%s was created %d times", n, c)
		}
	}
}
