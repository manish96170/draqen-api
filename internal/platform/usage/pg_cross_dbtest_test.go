//go:build dbtest

package usage_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

// limit100 gives every limit key a limit of 100.
type limit100 struct{ noLimits }

func (limit100) Limit(context.Context, uuid.UUID, string) (int64, bool) { return 100, true }

var testCat = map[string]events.CatEvent{
	"usage.limit_warning": {Type: "usage.limit_warning", Visibility: "internal", Idempotency: "V", Ordering: "W", Topics: []string{"events-notifications"}},
	"usage.limit_reached": {Type: "usage.limit_reached", Visibility: "internal", Idempotency: "V", Ordering: "W", Audit: true, Topics: []string{"events-notifications"}},
}

const evGrants = `GRANT EXECUTE ON FUNCTION ops.next_sync_id(int), audit.write(text, text, text, text, uuid, jsonb) TO draqen_app;`

func evDeps() events.Deps {
	return events.Deps{Catalogue: func(t string) (events.CatEvent, bool) { c, ok := testCat[t]; return c, ok }}
}

// evCtx is a context with NO event dependencies on purpose: the sink must bring its own (the ticker flush runs on a background context).
func evCtx() context.Context { return bg }

func newCrossSink(t *testing.T) (*usage.PgSink, *testkit.TestDB, *faultPool) {
	t.Helper()
	d := testkit.NewDB(t)
	d.OwnerExec(t, standIn+evGrants)
	dbh, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: d.DSN(), PoolMax: 4, ConnectTimeout: 5e9}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dbh.Close)
	fp := &faultPool{DB: dbh}
	s, err := usage.NewPgSink(fp, usage.WithCrossings(evDeps()))
	if err != nil {
		t.Fatal(err)
	}
	return s, d, fp
}

// want asserts the number of rows of a query as the schema owner scoped to ws (FORCE RLS applies to the owner too).
func want(t *testing.T, d *testkit.TestDB, ws uuid.UUID, from string, n int) {
	t.Helper()
	d.OwnerExec(t, fmt.Sprintf(`SELECT set_config('app.workspace_id', '%s', false);
		DO $$ BEGIN IF (SELECT count(*) FROM %s) <> %d THEN RAISE EXCEPTION 'count mismatch'; END IF; END $$`, ws, from, n))
}

func meterFor(t *testing.T, s *usage.PgSink) *usage.Buffered {
	t.Helper()
	m, err := usage.New(usage.Deps{Sink: s, Clock: clock.Fake(t0), Limits: limit100{}})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCrossingCommitsWithCountersAndTheEvent(t *testing.T) {
	s, d, _ := newCrossSink(t)
	m := meterFor(t, s)
	m.Add(bg, wsA, "rule_evaluations", "", 85)
	if err := m.Flush(evCtx()); err != nil {
		t.Fatal(err)
	}
	want(t, d, wsA, "usage_events WHERE kind = 'warning_80'", 1)
	want(t, d, wsA, "outbox WHERE type = 'usage.limit_warning' AND idempotency_key = 'usage.limit_warning:usage:rule_runs:2026-11-01:80'", 1)
	want(t, d, wsA, "usage_events", 1)
	m.Add(bg, wsA, "rule_evaluations", "", 15)
	if err := m.Flush(evCtx()); err != nil {
		t.Fatal(err)
	}
	want(t, d, wsA, "usage_events", 3) // 80 stays, 95 and 100 are new
	want(t, d, wsA, "outbox WHERE type = 'usage.limit_reached'", 1)
	want(t, d, wsA, "audit_log WHERE action = 'usage.limit_reached'", 1)
	want(t, d, wsB, "usage_events", 0)
}

func TestCrashBeforeCommitLeavesNoCounterNoCrossingNoEvent(t *testing.T) {
	s, d, fp := newCrossSink(t)
	m := meterFor(t, s)
	m.Add(bg, wsA, "rule_evaluations", "", 100)
	fp.commitCrash = true
	if err := m.Flush(evCtx()); err == nil {
		t.Fatal("want the crash")
	}
	fp.commitCrash = false
	want(t, d, wsA, "usage_counters", 0)
	want(t, d, wsA, "usage_events", 0)
	want(t, d, wsA, "outbox", 0)
	want(t, d, wsA, "audit_log", 0)
	if err := m.Flush(evCtx()); err != nil {
		t.Fatal(err)
	}
	want(t, d, wsA, "usage_events", 3)
	want(t, d, wsA, "outbox", 3)
}

func TestCrossingsAreIsolatedPerWorkspace(t *testing.T) {
	s, d, _ := newCrossSink(t)
	m := meterFor(t, s)
	m.Add(bg, wsA, "rule_evaluations", "", 100)
	m.Add(bg, wsB, "rule_evaluations", "", 10)
	if err := m.Flush(evCtx()); err != nil {
		t.Fatal(err)
	}
	want(t, d, wsA, "usage_events", 3)
	want(t, d, wsB, "usage_events", 0)
}

func TestLicensesIsSystemOnlyAndUsageEventsIsTenantScoped(t *testing.T) {
	d := testkit.NewDB(t)
	var lic, ev, force bool
	err := d.Pool().QueryRow(bg, `SELECT has_table_privilege('draqen_app', 'licenses', 'SELECT'), has_any_column_privilege('draqen_app', 'usage_events', 'INSERT'),
		(SELECT relforcerowsecurity FROM pg_class WHERE relname = 'usage_events')`).Scan(&lic, &ev, &force)
	if err != nil {
		t.Fatal(err)
	}
	if lic || !ev || !force {
		t.Fatalf("licenses readable by tenants %v, usage_events insert %v, forced RLS %v", lic, ev, force)
	}
}
