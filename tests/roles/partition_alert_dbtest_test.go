//go:build dbtest

package roles

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/partitions/gate"
)

const u67Alerts = `SELECT count(*), coalesce(min(idempotency_key), ''), coalesce(min(envelope #>> '{payload,row_count}'), ''), coalesce(min(envelope #>> '{payload,action}'), ''), count(*) FILTER (WHERE relayed_at IS NULL)
  FROM outbox WHERE type = 'system.partition_default_used' AND workspace_id IS NULL`

func TestU67DefaultRowRaisesTheAlertThroughTheOutbox(t *testing.T) {
	e := setup(t)
	u67Run(t, e, u67Now)
	u67Run(t, e, time.Now()) // the alert row itself is written at the database's real time
	ctx := context.Background()
	clk := clock.Fake(u67Now)
	d, err := db.Open(ctx, db.Config{Mode: db.ModePG, Profile: db.ProfileScheduler, AppDSN: e.dsn("draqen_app", "draqen"), SystemDSN: e.dsn("draqen_system", "draqen"),
		PoolMax: 4, ConnectTimeout: 5 * time.Second}, clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	tick := gate.GateTick(d, clk, gate.Alerts{Default: gate.OutboxAlert(d, clk)})
	su := e.conn(t, "postgres", "draqen")
	count := func() (n int, ik, rows, action string) {
		t.Helper()
		var open int
		if err := su.QueryRow(ctx, u67Alerts).Scan(&n, &ik, &rows, &action, &open); err != nil {
			t.Fatal(err)
		}
		return n, ik, rows, action
	}
	if err := tick(ctx); err != nil {
		t.Fatalf("a clean tick: %v", err)
	}
	if n, _, _, _ := count(); n != 0 {
		t.Fatalf("an alert without a default row: %d", n)
	}
	if err := u67Insert(e, t, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := tick(ctx); err != nil {
			t.Fatalf("tick: %v", err)
		}
	}
	if n, ik, rows, action := count(); n != 1 || ik != "system.partition_default_used:outbox:"+time.Now().UTC().Format("2006-01-02") || rows != "1" || action != "alarm_only" {
		t.Fatalf("alert rows = %d %q rows=%s action=%s (want one per table and day)", n, ik, rows, action)
	}
	if _, err := u67Creator(e, t, "draqen_migrate", u67Now).Rehome(ctx, "outbox"); err != nil {
		t.Fatal(err)
	}
	if err := tick(ctx); err != nil {
		t.Fatal(err)
	}
	if n, _, _, _ := count(); n != 1 {
		t.Fatalf("a new alert after the rows were moved: %d", n)
	}
}

func TestU67AlertFunctionIsSystemOnlyAndTakesNoForgedData(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	const call = `SELECT ops.raise_partition_default_used($1)`
	for _, role := range []string{"draqen_app", "draqen_worker", "draqen_authn", "draqen_public", "draqen_reporting"} {
		if _, err := e.conn(t, role, "draqen").Exec(ctx, call, "outbox"); err == nil {
			t.Errorf("%s can call the alert function", role)
		}
	}
	sys := e.conn(t, "draqen_system", "draqen")
	var wrote bool
	if err := sys.QueryRow(ctx, call, "outbox").Scan(&wrote); err != nil || wrote {
		t.Fatalf("an open gate wrote an event: %v %v", wrote, err)
	}
	if _, err := sys.Exec(ctx, call, "nope"); err == nil {
		t.Fatal("a table without a gate row is accepted")
	}
	if _, err := sys.Exec(ctx, `INSERT INTO outbox (id, created_at, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
	  VALUES (gen_random_uuid(), now(), NULL, 0, 'system.partition_default_used', 'system', gen_random_uuid(), 'k', '{}', '{}', 'x')`); err == nil {
		t.Fatal("the system role inserts the event itself")
	}
}

// An upgraded database has partitions the OLD creator made after the migration's bootstrap list (here: every child of outbox, stripped of the definer
// grant). The alert works through the parent regardless (PostgreSQL checks the privilege on the named table only), and the next creator run restores the
// grant on those children, so grant parity holds again. A partition the creator makes later copies the parent's ACL, definer included.
func TestU67AlertWorksOnPartitionsCreatedBeforeTheGrantAndHealsThem(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	u67Run(t, e, u67Now.AddDate(0, 0, 14)) // late partitions, made after the migration
	u67Run(t, e, time.Now())
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(ctx, `DO $$ DECLARE r regclass; BEGIN FOR r IN SELECT inhrelid::regclass FROM pg_inherits WHERE inhparent = 'outbox'::regclass LOOP
	  EXECUTE 'REVOKE INSERT ON ' || r || ' FROM draqen_definer'; EXECUTE 'REVOKE INSERT (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key) ON ' || r || ' FROM draqen_definer'; END LOOP; END $$`); err != nil {
		t.Fatal(err)
	}
	if len(partitionDiffs(t, e)) == 0 {
		t.Fatal("the simulation left the children equal to the parent")
	}
	if err := u67Insert(e, t, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var wrote bool
	if err := e.conn(t, "draqen_system", "draqen").QueryRow(ctx, `SELECT ops.raise_partition_default_used('outbox')`).Scan(&wrote); err != nil || !wrote {
		t.Fatalf("the alert on children without the definer grant: wrote=%v err=%v", wrote, err)
	}
	res := u67Run(t, e, u67Now)
	if res.Regranted == 0 {
		t.Fatal("the creator did not restore the grants")
	}
	if d := partitionDiffs(t, e); len(d) > 0 {
		t.Fatalf("grant parity after the creator ran: %v", d)
	}
	if again := u67Run(t, e, u67Now); again.Regranted != 0 {
		t.Fatalf("a second run regranted %d", again.Regranted)
	}
	u67Run(t, e, u67Now.AddDate(0, 0, 40))
	if d := partitionDiffs(t, e); len(d) > 0 {
		t.Fatalf("a partition made by the creator differs from its parent: %v", d)
	}
}
