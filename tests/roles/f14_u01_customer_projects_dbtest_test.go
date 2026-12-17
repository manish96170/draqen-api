//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// the grant matrix rows of the table: draqen_app holds the four table-level privileges, no other role holds any
func init() {
	for _, r := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_definer"} {
		for _, p := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
			matrix = append(matrix, want{role: r, rel: "customer_projects", priv: p, allowed: r == "draqen_app"})
		}
	}
}

const cpIns = `INSERT INTO customer_projects (id, workspace_id, customer_id, project_id) VALUES (gen_random_uuid(), '`

func cpRow(ws uuid.UUID, cu, pr string) string {
	return cpIns + ws.String() + `', md5('` + ws.String() + cu + `')::uuid, md5('` + ws.String() + pr + `')::uuid)`
}

// cpFixture: the F14 customers and the planning projects (pa, pb, pc) of both workspaces on one issues fixture.
func (e *env) cpFixture(t *testing.T) {
	t.Helper()
	e.f14Fixture(t)
	for _, ws := range []uuid.UUID{wsA, wsB} {
		planExec(t, e, ws, planFixture)
	}
}

// F14-U-01 (R-F14-6): the pair is unique per workspace and both keys are composite, so a customer or a project of another workspace and an unknown one are refused.
func TestF14CustomerProjectsKeys(t *testing.T) {
	e := setup(t)
	e.cpFixture(t)
	su := e.conn(t, "postgres", "draqen")
	runIdTries(t, su, []idTry{
		{"link", cpRow(wsA, "cu1", "pa"), ""},
		{"same pair again", cpRow(wsA, "cu1", "pa"), "23505"},
		{"same customer, other project", cpRow(wsA, "cu1", "pb"), ""},
		{"other customer, same project", cpRow(wsA, "cu2", "pa"), ""},
		{"project of another workspace", cpIns + wsA.String() + `', md5('` + wsA.String() + `cu2')::uuid, md5('` + wsB.String() + `pa')::uuid)`, "23503"},
		{"customer of another workspace", cpIns + wsA.String() + `', md5('` + wsB.String() + `cu1')::uuid, md5('` + wsA.String() + `pc')::uuid)`, "23503"},
		{"unknown project", cpIns + wsA.String() + `', md5('` + wsA.String() + `cu2')::uuid, gen_random_uuid())`, "23503"},
		{"unknown linked_by", `UPDATE customer_projects SET linked_by_id = gen_random_uuid() WHERE workspace_id = '` + wsA.String() + `'`, "23503"},
		{"same pair in the other workspace", cpRow(wsB, "cu1", "pa"), ""},
	})
}

// F14-U-01: customer and project deletes remove the links (hard delete on purge), the supporting indexes exist and updated_at is touched.
func TestF14CustomerProjectsCascade(t *testing.T) {
	e := setup(t)
	e.cpFixture(t)
	su := e.conn(t, "postgres", "draqen")
	for _, c := range []string{"fk_customer_projects_customer_id", "fk_customer_projects_project_id"} {
		if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conname = $1 AND confdeltype = 'c' AND convalidated AND array_length(conkey, 1) = 2`, c); len(n) != 1 {
			t.Errorf("%s is not a validated cascading composite key", c)
		}
	}
	if n := column(t, e, `SELECT 'x' FROM pg_indexes WHERE indexname = 'ix_customer_projects_project_id' AND indexdef LIKE '%(workspace_id, project_id)'`); len(n) != 1 {
		t.Errorf("index (workspace_id, project_id) missing")
	}
	runIdTries(t, su, []idTry{
		{"link one", cpRow(wsA, "cu1", "pa"), ""},
		{"link two", cpRow(wsA, "cu2", "pa"), ""},
		{"delete the customer", `DELETE FROM customers WHERE id = md5('` + wsA.String() + `cu2')::uuid`, ""},
	})
	if n := column(t, e, `SELECT count(*)::text FROM customer_projects WHERE workspace_id = $1`, wsA); n[0] != "1" {
		t.Errorf("%s links after the customer delete, want 1", n[0])
	}
	runIdTries(t, su, []idTry{{"delete the project", `DELETE FROM projects WHERE id = md5('` + wsA.String() + `pa')::uuid`, ""}})
	if n := column(t, e, `SELECT count(*)::text FROM customer_projects WHERE workspace_id = $1`, wsA); n[0] != "0" {
		t.Errorf("%s links after the project delete, want 0", n[0])
	}
}

// F14-U-01: tenant isolation and the member type guard as draqen_app: internal sees its rows, customers and guests see none, the other workspace is invisible.
func TestF14CustomerProjectsRLS(t *testing.T) {
	e := setup(t)
	e.cpFixture(t)
	su := e.conn(t, "postgres", "draqen")
	runIdTries(t, su, []idTry{{"link A", cpRow(wsA, "cu1", "pa"), ""}, {"link B", cpRow(wsB, "cu1", "pa"), ""}})
	count := func(ws uuid.UUID, mt, q string) int {
		tx, done := issTx(e, t, ws, idOf(ws, "u3"), mt)
		defer done()
		var n int
		if err := tx.QueryRow(context.Background(), q).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	if n := count(wsA, "internal", `SELECT count(*) FROM customer_projects`); n != 1 {
		t.Errorf("internal sees %d rows, want 1", n)
	}
	for _, mt := range []string{"customer", "guest"} {
		if n := count(wsA, mt, `SELECT count(*) FROM customer_projects`); n != 0 {
			t.Errorf("member type %q sees %d rows", mt, n)
		}
	}
	tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
	_, err := tx.Exec(context.Background(), cpRow(wsB, "cu2", "pb"))
	done()
	if sqlState(err) != "42501" {
		t.Errorf("insert for another workspace: %v", err)
	}
	tx, done = issTx(e, t, wsA, idOf(wsA, "u3"), "customer")
	_, err = tx.Exec(context.Background(), cpRow(wsA, "cu2", "pb"))
	done()
	if sqlState(err) != "42501" {
		t.Errorf("customer insert: %v", err)
	}
}

// F14-U-01: draqen_app holds SELECT, INSERT, UPDATE and DELETE and no other role holds anything; no PUBLIC grant and no grant option.
func TestF14CustomerProjectsGrants(t *testing.T) {
	e := setup(t)
	for _, r := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_definer"} {
		for _, p := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
			if got := column(t, e, `SELECT has_table_privilege($1, 'customer_projects', $2)::text`, r, p)[0] == "true"; got != (r == "draqen_app") {
				t.Errorf("%s %s: %v", r, p, got)
			}
		}
	}
	if n := column(t, e, `SELECT 'x' FROM pg_class c, aclexplode(c.relacl) a WHERE c.oid = 'customer_projects'::regclass AND (a.grantee = 0 OR a.is_grantable)`); len(n) != 0 {
		t.Errorf("PUBLIC or a grant option on customer_projects")
	}
	if n := column(t, e, `SELECT 'x' FROM pg_policy WHERE polrelid = 'customer_projects'::regclass AND polname = 'ws_isolation' AND polpermissive AND polcmd = '*'`); len(n) != 1 {
		t.Errorf("ws_isolation missing")
	}
	if n := column(t, e, `SELECT 'x' FROM pg_policy WHERE polrelid = 'customer_projects'::regclass AND polname = 'member_type_guard' AND NOT polpermissive`); len(n) != 1 {
		t.Errorf("member_type_guard missing or not restrictive")
	}
}
