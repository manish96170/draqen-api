//go:build dbtest

package roles

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

const u67Fingerprint = `SELECT count(*), coalesce(md5(string_agg(o::text, '|' ORDER BY o.id)), '') FROM outbox o`

func u67Print(t *testing.T, e *env) (n int64, sum string) {
	t.Helper()
	if err := e.conn(t, "postgres", "draqen").QueryRow(context.Background(), u67Fingerprint).Scan(&n, &sum); err != nil {
		t.Fatal(err)
	}
	return n, sum
}

func u67Forced(t *testing.T, e *env, rel string) bool {
	t.Helper()
	var forced bool
	if err := e.conn(t, "postgres", "draqen").QueryRow(context.Background(), `SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = to_regclass($1)`, "public."+rel).Scan(&forced); err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return forced
}

func TestU67RehomeMovesDefaultRowsWithoutLoss(t *testing.T) {
	e := setup(t)
	u67Run(t, e, u67Now)
	at := []time.Time{time.Date(2030, 1, 1, 1, 0, 0, 0, time.UTC), time.Date(2030, 1, 1, 5, 0, 0, 0, time.UTC), time.Date(2030, 1, 2, 3, 0, 0, 0, time.UTC),
		time.Date(2025, 6, 1, 3, 0, 0, 0, time.UTC), time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)}
	for _, a := range at {
		if err := u67Insert(e, t, a); err != nil {
			t.Fatal(err)
		}
	}
	if rows, state := u67Gate(t, e, "outbox"); rows != 4 || state != "block" {
		t.Fatalf("gate before = %d %s", rows, state)
	}
	n0, sum0 := u67Print(t, e)
	res, err := u67Creator(e, t, "draqen_migrate", u67Now).Rehome(context.Background(), "outbox")
	if err != nil {
		t.Fatalf("rehome: %v", err)
	}
	if res.Moved != 4 || len(res.Created) != 3 || res.Existing != 0 {
		t.Fatalf("result = %+v", res)
	}
	if n1, sum1 := u67Print(t, e); n1 != n0 || sum1 != sum0 {
		t.Fatalf("rows changed: %d %s -> %d %s", n0, sum0, n1, sum1)
	}
	for i, want := range []string{"outbox_2030_01_01", "outbox_2030_01_01", "outbox_2030_01_02", "outbox_2025_06_01", "outbox_2026_12_25"} {
		if got := u67Home(t, e, at[i]); got != want {
			t.Errorf("row %v sits in %s, want %s", at[i], got, want)
		}
	}
	if rows, state := u67Gate(t, e, "outbox"); rows != 0 || state != "open" {
		t.Fatalf("gate after = %d %s", rows, state)
	}
	if err := u67Check(t, e, "draqen_app"); err != nil {
		t.Fatalf("writers are still refused: %v", err)
	}
	for _, rel := range []string{"outbox_default", "outbox_2030_01_01", "outbox_2030_01_02", "outbox_2025_06_01", "outbox_2026_12_25"} {
		if !u67Forced(t, e, rel) {
			t.Errorf("%s lost ENABLE or FORCE ROW LEVEL SECURITY", rel)
		}
	}
	if again, err := u67Creator(e, t, "draqen_migrate", u67Now).Rehome(context.Background(), "outbox"); err != nil || again.Moved != 0 || len(again.Created) != 0 {
		t.Fatalf("second run = %+v %v", again, err)
	}
	if _, err := u67Creator(e, t, "draqen_migrate", u67Now).Run(context.Background()); err != nil {
		t.Fatalf("the creator fails after a rehome: %v", err)
	}
}

func TestU67RehomeMonthlyTableAndStaleGate(t *testing.T) {
	e := setup(t)
	u67Run(t, e, u67Now)
	su, ctx := e.conn(t, "postgres", "draqen"), context.Background()
	if _, err := su.Exec(ctx, `INSERT INTO change_log (id, workspace_id, sync_id, seq, entity_type, entity_id, action, scope, audience, channels, created_at)
	  SELECT gen_random_uuid(), gen_random_uuid(), g, 0, 'x', gen_random_uuid(), 'create', '{}', '{}', '{}', '2031-05-10 00:00+00'::timestamptz + g * interval '1 day' FROM generate_series(1, 3) g`); err != nil {
		t.Fatal(err)
	}
	res, err := u67Creator(e, t, "draqen_migrate", u67Now).Rehome(ctx, "change_log")
	if err != nil || res.Moved != 3 || len(res.Created) != 1 || res.Created[0] != "change_log_2031_05" {
		t.Fatalf("rehome = %+v %v", res, err)
	}
	var n int64
	if err := su.QueryRow(ctx, `SELECT count(*) FROM change_log_2031_05`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("rows in the new month: %d %v", n, err)
	}
}

func TestU67RehomeRefusesWhatItShould(t *testing.T) {
	e := setup(t)
	u67Run(t, e, u67Now)
	for _, role := range []string{"draqen_app", "draqen_system"} {
		if _, err := u67Creator(e, t, role, u67Now).Rehome(context.Background(), "outbox"); err == nil {
			t.Errorf("%s re-homed rows", role)
		}
	}
	if _, err := u67Creator(e, t, "draqen_migrate", u67Now).Rehome(context.Background(), "nope"); !errors.Is(err, partitions.ErrUnknownTable) {
		t.Errorf("unknown table: %v", err)
	}
}

func TestU67RehomeClearsAStaleGateCount(t *testing.T) {
	e := setup(t)
	u67Run(t, e, u67Now)
	su, ctx := e.conn(t, "postgres", "draqen"), context.Background()
	if _, err := su.Exec(ctx, `UPDATE partition_gate SET default_rows = 2 WHERE parent_table = 'outbox'`); err != nil {
		t.Fatal(err)
	}
	if res, err := u67Creator(e, t, "draqen_migrate", u67Now).Rehome(ctx, "outbox"); err != nil || res.Moved != 0 {
		t.Fatalf("rehome = %+v %v", res, err)
	}
	if rows, state := u67Gate(t, e, "outbox"); rows != 0 || state != "open" {
		t.Fatalf("gate = %d %s", rows, state)
	}
}
