//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authzepoch"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// An epoch that goes back could let a cache serve a revoked allow: no role can lower one, jump it, delete a row or move a row.
func TestEpochsNeverDecreaseAndHaveNoOtherWritePath(t *testing.T) {
	e := setup(t)
	app := e.conn(t, "draqen_app", "draqen")
	ctx := context.Background()
	bump(t, app, wsA, authzepoch.Change{Roles: true, Subjects: []uuid.UUID{userU}})
	bump(t, app, wsA, authzepoch.Change{Roles: true, Subjects: []uuid.UUID{userU}})
	cases := []struct{ name, sql, want string }{
		{"lower the workspace epoch", `UPDATE authz_epochs SET authz_epoch = authz_epoch - 1 WHERE subject_id = '00000000-0000-0000-0000-000000000000'`, "23514"},
		{"reset an epoch", `UPDATE authz_epochs SET authz_epoch = 1`, "23514"},
		{"lower a member epoch", `UPDATE authz_epochs SET authz_epoch = authz_epoch - 1 WHERE subject_id <> '00000000-0000-0000-0000-000000000000'`, "23514"},
		{"zero epoch", `UPDATE authz_epochs SET authz_epoch = 0`, "23514"},
		{"delete a row", `DELETE FROM authz_epochs`, "42501"},
		{"truncate", `TRUNCATE authz_epochs`, "42501"},
		{"jump by two", `UPDATE authz_epochs SET authz_epoch = authz_epoch + 2`, "23514"},
		{"move a row", `UPDATE authz_epochs SET workspace_id = gen_random_uuid()`, "42501"},
		{"turn a member row into the workspace row", `UPDATE authz_epochs SET subject_id = '00000000-0000-0000-0000-000000000000' WHERE subject_id <> '00000000-0000-0000-0000-000000000000'`, "42501"},
		{"rewrite the transaction mark", `UPDATE authz_epochs SET bumped_mark = ''`, "42501"},
		{"rewrite the surrogate id", `UPDATE authz_epochs SET id = gen_random_uuid()`, "42501"},
	}
	if _, err := app.Exec(ctx, `SELECT set_config('app.workspace_id', $1, false)`, wsA.String()); err != nil {
		t.Fatal(err)
	}
	defer resetGUC(t, app)
	for _, c := range cases {
		if _, err := app.Exec(ctx, c.sql); sqlState(err) != c.want {
			t.Errorf("%s: got %v, want SQLSTATE %s", c.name, err, c.want)
		}
	}
	var re, ae int64
	if err := app.QueryRow(ctx, `SELECT (SELECT authz_epoch FROM authz_epochs WHERE subject_id = '00000000-0000-0000-0000-000000000000'), (SELECT authz_epoch FROM authz_epochs WHERE subject_id <> '00000000-0000-0000-0000-000000000000')`).Scan(&re, &ae); err != nil || re != 2 || ae != 2 {
		t.Fatalf("a refused write changed an epoch: %d %d %v", re, ae, err)
	}
}

// Only draqen_app (and draqen_definer, read-only, for set_context) holds a privilege; the other runtime roles hold none.
func TestEpochTablesAreForAppAndDefinerOnly(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for _, tbl := range []string{"authz_epochs"} {
		for _, role := range []string{"draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting"} {
			if _, err := e.conn(t, role, "draqen").Exec(ctx, `SELECT * FROM `+tbl); sqlState(err) != "42501" {
				t.Errorf("%s reads %s: %v", role, tbl, err)
			}
		}
		var def, defWrite bool
		if err := e.conn(t, "postgres", "draqen").QueryRow(ctx, `SELECT has_table_privilege('draqen_definer', $1, 'SELECT'),
		  has_table_privilege('draqen_definer', $1, 'INSERT') OR has_table_privilege('draqen_definer', $1, 'UPDATE')`, tbl).Scan(&def, &defWrite); err != nil || !def || defWrite {
			t.Errorf("%s: definer read=%v write=%v (%v)", tbl, def, defWrite, err)
		}
	}
}

// ws_isolation: A cannot read or write the rows of B, with the GUC unset, empty, A or B, and a forged GUC reaches only what the GUC names.
func TestEpochRowsAreTenantIsolatedUnderEveryGUCState(t *testing.T) {
	e := setup(t)
	app := e.conn(t, "draqen_app", "draqen")
	bump(t, app, wsA, authzepoch.Change{Roles: true, Subjects: []uuid.UUID{userU}})
	bump(t, app, wsB, authzepoch.Change{Roles: true, Subjects: []uuid.UUID{userU}})
	ctx := context.Background()
	for _, g := range gucStates {
		resetGUC(t, app)
		_, _ = app.Exec(ctx, g.sql)
		var a, b int
		_ = app.QueryRow(ctx, `SELECT count(*) FILTER (WHERE workspace_id = $1), count(*) FILTER (WHERE workspace_id = $2) FROM authz_epochs`, wsA, wsB).Scan(&a, &b)
		wantA, wantB := 2*btoi(g.name == "workspace A"), 2*btoi(g.name == "workspace B")
		if a != wantA || b != wantB {
			t.Errorf("GUC %s: sees %d rows of A and %d of B", g.name, a, b)
		}
		for _, q := range []string{`INSERT INTO authz_epochs (workspace_id, subject_id) VALUES ($1, gen_random_uuid())`, `UPDATE authz_epochs SET authz_epoch = authz_epoch + 1 WHERE workspace_id = $1`} {
			tag, err := app.Exec(ctx, q, wsA)
			if g.name != "workspace A" && (sqlState(err) != "42501" && tag.RowsAffected() != 0) {
				t.Errorf("GUC %s: wrote a row of A with %q: %v", g.name, q, err)
			}
		}
	}
	resetGUC(t, app)
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// B02/item 56: set_context reads the epochs of the workspace it has just set, not of the GUC the session had before; The context is forgeable
// (01 3.0.1): a session may ask for the pair of any workspace, and may reach its rows through ws_isolation as on every tenant table; what it can do
// to them is limited to a bump (TestForgedContextCanOnlyBumpByOne).
func TestSetContextReadsTheWorkspaceItSets(t *testing.T) {
	e := setup(t)
	app := e.conn(t, "draqen_app", "draqen")
	bump(t, app, wsB, authzepoch.Change{Roles: true, Subjects: []uuid.UUID{userU}})
	ctx := context.Background()
	tx, _ := app.Begin(ctx)
	defer func() { _ = tx.Rollback(ctx) }()
	_, _ = tx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String())
	var p reqctx.Epochs
	if err := tx.QueryRow(ctx, `SELECT roles_epoch, authz_epoch FROM app.set_context($1, $2, 'internal', 'user')`, wsB, userU).Scan(&p.Roles, &p.Subject); err != nil || p != (reqctx.Epochs{Roles: 1, Subject: 1}) {
		t.Fatalf("a stale GUC of A hid B's pair: %+v %v", p, err)
	}
	var cur string
	_ = tx.QueryRow(ctx, `SELECT current_setting('app.workspace_id')`).Scan(&cur)
	if cur != wsB.String() {
		t.Fatalf("context not switched: %s", cur)
	}
}
