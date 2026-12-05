//go:build dbtest

package roles

import (
	"context"
	"testing"
)

// Tenant isolation of the sixteen tenant tables on the real roles, the closed vouchers table, the updated_at trigger and the second apply.
func TestBaseTablesIsolation(t *testing.T) {
	e := setup(t)
	for _, rel := range u112Tables {
		for _, c := range []struct{ role, state string }{{"draqen_app", wsA.String()}, {"draqen_app", ""}, {"draqen_app", "empty"}} {
			tx, done := inRole(e, t, c.role, c.state)
			var n int
			if err := tx.QueryRow(context.Background(), `SELECT count(*) FROM `+rel).Scan(&n); err != nil || n != 0 {
				t.Errorf("%s as %s in %q sees %d rows (%v), want 0", rel, c.role, c.state, n, err)
			}
			done()
		}
		tableShape(t, e, rel)
		for _, r := range []string{"draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting"} {
			tx, done := inRole(e, t, r, wsA.String())
			if _, st := try(tx, `SELECT count(*) FROM `+rel); st != "42501" {
				t.Errorf("%s reads %s: state %q, want 42501", r, rel, st)
			}
			done()
		}
	}
	isolationTries(t, e)
	tx, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	var ok bool
	if err := tx.QueryRow(context.Background(), `UPDATE glossaries SET name = 'y', updated_at = '2000-01-01' WHERE name = 'a' RETURNING updated_at > '2020-01-01'`).Scan(&ok); err != nil || !ok {
		t.Errorf("updated_at after an update: %v %v", ok, err)
	}
	if n := e.migrateUp(t); n != 0 {
		t.Errorf("second apply ran %d files", n)
	}
}

func tableShape(t *testing.T, e *env, rel string) {
	t.Helper()
	if got := scalarOf(e, t, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, rel); got != "truetrue" {
		t.Errorf("%s row level security: %s", rel, got)
	}
	if got := scalarOf(e, t, `SELECT string_agg(policyname || ':' || cmd || ':' || permissive || ':' || qual || ':' || with_check, '|') FROM pg_policies WHERE tablename = $1`, rel); got != "ws_isolation:ALL:PERMISSIVE:"+canon+":"+canon {
		t.Errorf("%s policy: %s", rel, got)
	}
	if got := scalarOf(e, t, `SELECT count(*)::text FROM information_schema.columns WHERE table_name = $1 AND column_name = 'workspace_id' AND is_nullable = 'NO'`, rel); got != "1" {
		t.Errorf("%s has no NOT NULL workspace_id", rel)
	}
	if got := scalarOf(e, t, `SELECT count(*)::text FROM pg_constraint WHERE conrelid = $1::regclass AND contype = 'u' AND pg_get_constraintdef(oid) = 'UNIQUE (workspace_id, id)'`, rel); got != "1" {
		t.Errorf("%s has no UNIQUE (workspace_id, id)", rel)
	}
}

// Rows of the other tenant stay unreachable and the instance and mirror tables refuse the app role writes.
func isolationTries(t *testing.T, e *env) {
	t.Helper()
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(context.Background(), `INSERT INTO glossaries (id, workspace_id, name) VALUES (`+idExpr+`, $1, 'b'), (`+idExpr+`, $2, 'a')`, wsB, wsA); err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(context.Background(), `INSERT INTO audit_sinks (id, workspace_id, kind, name, config) VALUES (`+idExpr+`, $1, 's3', 'b', '{}')`, wsB); err != nil {
		t.Fatal(err)
	}
	runTries(t, e, wsA, []cfgTry{
		{"reads only the own glossary", `SELECT count(*) FROM glossaries WHERE name = 'a'`, nil, 1, ""},
		{"update reaches no other workspace", `UPDATE glossaries SET name = 'z' WHERE name = 'b'`, nil, 0, ""},
		{"delete reaches no other workspace", `DELETE FROM audit_sinks`, nil, 0, ""},
		{"move a row to another workspace", `UPDATE glossaries SET workspace_id = $1`, []any{wsB}, 0, "42501"},
		{"vouchers are closed to the app role", `SELECT count(*) FROM vouchers`, nil, 0, "42501"},
		{"voucher insert", insVoucher, []any{"CLOSED-1", "percent", 5, nil, nil, nil, 0}, 0, "42501"},
		{"invoice insert", `INSERT INTO invoices (id, workspace_id, subscription_id, external_invoice_id, status, currency, subtotal_cents, total_cents) VALUES (` + idExpr + `, $1, gen_random_uuid(), 'x', 'open', 'USD', 0, 0)`, []any{wsA}, 0, "42501"},
		{"subscription update", `UPDATE subscriptions SET status = 'active'`, nil, 0, "42501"},
	})
}
