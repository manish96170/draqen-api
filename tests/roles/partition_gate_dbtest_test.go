//go:build dbtest

package roles

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

func u67Check(t *testing.T, e *env, role string, parents ...string) error {
	t.Helper()
	return partitions.Check(context.Background(), e.conn(t, role, "draqen"), parents...)
}

func TestU67GateFlipsOnADefaultRowAndClearsWhenItIsGone(t *testing.T) {
	e := setup(t)
	u67Run(t, e, u67Now)
	su, ctx := e.conn(t, "postgres", "draqen"), context.Background()
	for _, role := range []string{"draqen_app", "draqen_worker", "draqen_system"} {
		if err := u67Check(t, e, role); err != nil {
			t.Fatalf("%s: a clean database must be open: %v", role, err)
		}
	}
	far := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := u67Insert(e, t, far); err != nil {
		t.Fatal(err)
	}
	if u67Home(t, e, far) != "outbox_default" {
		t.Fatal("the row did not land in the default partition")
	}
	if rows, state := u67Gate(t, e, "outbox"); rows != 1 || state != "block" {
		t.Fatalf("gate = %d %s", rows, state)
	}
	if err := u67Check(t, e, "draqen_app", "outbox"); !errors.Is(err, partitions.ErrMaintenance) {
		t.Fatalf("a writer of outbox is not refused: %v", err)
	}
	if err := u67Check(t, e, "draqen_app", "change_log"); err != nil {
		t.Fatalf("another table is blocked too: %v", err)
	}
	if err := u67Insert(e, t, far.Add(time.Hour)); err != nil {
		t.Fatalf("the trigger must count, not refuse: %v", err)
	}
	if rows, _ := u67Gate(t, e, "outbox"); rows != 2 {
		t.Fatalf("two default rows counted as %d", rows)
	}
	if err := u67Insert(e, t, time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("a row with a partition is refused: %v", err)
	}
	if _, err := su.Exec(ctx, `DELETE FROM outbox_default`); err != nil {
		t.Fatal(err)
	}
	if rows, state := u67Gate(t, e, "outbox"); rows != 0 || state != "open" {
		t.Fatalf("gate after the move = %d %s", rows, state)
	}
	if err := u67Check(t, e, "draqen_app"); err != nil {
		t.Fatalf("not cleared: %v", err)
	}
}

func TestU67GateCountsStatementsRowMovementAndTruncate(t *testing.T) {
	e := setup(t)
	u67Run(t, e, u67Now)
	su, ctx := e.conn(t, "postgres", "draqen"), context.Background()
	if _, err := su.Exec(ctx, `INSERT INTO outbox (id, created_at, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
	  SELECT gen_random_uuid(), '2031-01-01'::timestamptz + g * interval '1 hour', gen_random_uuid(), 0, 'x', 'x', gen_random_uuid(), 'k', '{}', '{}', g::text FROM generate_series(1, 3) g`); err != nil {
		t.Fatal(err)
	}
	if rows, _ := u67Gate(t, e, "outbox"); rows != 3 {
		t.Fatalf("a three row statement counted %d", rows)
	}
	if _, err := su.Exec(ctx, `UPDATE outbox SET created_at = '2026-12-26 00:00+00' WHERE created_at = '2031-01-01 01:00+00'`); err != nil {
		t.Fatal(err)
	}
	if rows, state := u67Gate(t, e, "outbox"); rows != 2 || state != "block" {
		t.Fatalf("row movement out of the default: %d %s", rows, state)
	}
	if _, err := su.Exec(ctx, `UPDATE outbox SET created_at = '2031-06-01 00:00+00' WHERE created_at = '2026-12-26 00:00+00'`); err != nil {
		t.Fatal(err)
	}
	if rows, _ := u67Gate(t, e, "outbox"); rows != 3 {
		t.Fatalf("row movement into the default: %d", rows)
	}
	if _, err := su.Exec(ctx, `TRUNCATE outbox_default`); err != nil {
		t.Fatal(err)
	}
	if rows, state := u67Gate(t, e, "outbox"); rows != 0 || state != "open" {
		t.Fatalf("truncate: %d %s", rows, state)
	}
}

func TestU67GateTableIsWritableOnlyByTheTrigger(t *testing.T) {
	e := setup(t)
	for _, role := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting"} {
		c := e.conn(t, role, "draqen")
		for _, q := range []string{`UPDATE partition_gate SET default_rows = 0`, `INSERT INTO partition_gate (parent_table) VALUES ('x')`, `DELETE FROM partition_gate`} {
			if _, err := c.Exec(context.Background(), q); err == nil || !strings.Contains(err.Error(), "42501") {
				t.Errorf("%s: %q: %v", role, q, err)
			}
		}
	}
}

func TestU67ReportAlertsAndNamesUnwatchedTables(t *testing.T) {
	e := setup(t)
	if err := u67Insert(e, t, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var alerted []string
	alert := func(_ context.Context, s partitions.State) error { alerted = append(alerted, s.Parent); return nil }
	sys := e.conn(t, "draqen_system", "draqen")
	blocked, err := partitions.Report(context.Background(), sys, alert)
	if err != nil || len(blocked) != 1 || blocked[0].Parent != "outbox" || len(alerted) != 1 {
		t.Fatalf("report = %v %v %v", blocked, alerted, err)
	}
	var _ db.Querier = sys
	owner := e.conn(t, "draqen_migrate", "draqen")
	for _, q := range []string{`CREATE TABLE zz_log (created_at timestamptz NOT NULL) PARTITION BY RANGE (created_at)`,
		`INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES ('zz_log_2026_12', 'zz_log', 'M', '2026-12-01 00:00+00', '2027-01-01 00:00+00')`} {
		if _, err := owner.Exec(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := partitions.Report(context.Background(), sys, alert); err == nil || !strings.Contains(err.Error(), "zz_log") {
		t.Fatalf("a registered table without a gate row is not reported: %v", err)
	}
	if err := u67Check(t, e, "draqen_app", "zz_log"); err == nil {
		t.Fatal("an unknown table passes the gate")
	}
	res, err := u67Creator(e, t, "draqen_migrate", u67Now).Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "no DEFAULT partition") || len(res.Created) != 35 {
		t.Fatalf("a table without a DEFAULT partition: created %d, err %v", len(res.Created), err)
	}
}
