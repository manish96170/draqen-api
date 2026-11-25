//go:build dbtest

package roles

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// R3-B01: an outsider holding SET on draqen_definer reads a tenant outbox envelope. The bootstrap must refuse it on every run, ops.check_roles must refuse it,
// and the process-start audit must refuse it even though the migration runner has nothing left to apply.
func TestOutsiderDefinerMemberIsRefusedOnEveryRun(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	for _, q := range []string{fmt.Sprintf(`CREATE ROLE outsider LOGIN PASSWORD '%s'`, e.pw), `GRANT draqen_definer TO outsider WITH SET TRUE, INHERIT FALSE, ADMIN FALSE`} {
		if _, err := su.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := su.Exec(ctx, e.rolesScript(t), pgx.QueryExecModeSimpleProtocol); err == nil || !strings.Contains(err.Error(), "outsider") {
		t.Fatalf("the bootstrap must refuse an outsider with SET on draqen_definer, got %v", err)
	}
	if n := e.migrateUp(t); n != 0 {
		t.Fatalf("a rerun applied %d migrations", n)
	}
	for _, final := range []string{"", "true"} {
		if _, err := e.conn(t, "draqen_migrate", "draqen").Exec(ctx, `SELECT ops.check_roles(`+final+`)`); sqlState(err) != "42501" {
			t.Errorf("ops.check_roles(%s) must refuse: %v", final, err)
		}
	}
	for _, u := range []string{"draqen_app", "draqen_worker", "draqen_system"} {
		if err := db.AssertRoleGraph(ctx, connQuerier{e.conn(t, u, "draqen")}); !errors.Is(err, db.ErrRoleViolation) || !strings.Contains(err.Error(), "outsider") {
			t.Errorf("the process-start audit as %s must refuse the outsider: %v", u, err)
		}
	}
	// the exposure the audit exists for: a no-op run leaves this readable
	bad := e.conn(t, "outsider", "draqen")
	if _, err := bad.Exec(ctx, `SET ROLE draqen_definer`); err != nil {
		t.Fatal(err)
	}
	if _, err := bad.Exec(ctx, `SELECT set_config('app.workspace_id', $1, false)`, wsB.String()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := bad.QueryRow(ctx, `SELECT count(envelope) FROM public.outbox WHERE workspace_id = $1`, wsB).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the repro does not reproduce the exposure: %d %v", n, err)
	}
	if _, err := su.Exec(ctx, `REVOKE draqen_definer FROM outsider`); err != nil {
		t.Fatal(err)
	}
	if err := db.AssertRoleGraph(ctx, connQuerier{e.conn(t, "draqen_app", "draqen")}); err != nil {
		t.Errorf("the clean state must pass the audit: %v", err)
	}
}

// The explicit, reviewed way to name another migration principal: a database-level setting only the database owner or a superuser can write.
func TestMigrationPrincipalCanBeDeclaredOnlyByTheDatabaseOwner(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	for _, q := range []string{`CREATE ROLE managed_owner NOLOGIN`, `GRANT draqen_definer TO managed_owner WITH SET TRUE, INHERIT FALSE, ADMIN FALSE`} {
		if _, err := su.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	app := connQuerier{e.conn(t, "draqen_app", "draqen")}
	if err := db.AssertRoleGraph(ctx, app); !errors.Is(err, db.ErrRoleViolation) {
		t.Fatalf("an undeclared principal must be refused: %v", err)
	}
	for _, who := range []string{"draqen_app", "draqen_system", "draqen_worker"} {
		if _, err := e.conn(t, who, "draqen").Exec(ctx, `ALTER DATABASE draqen SET draqen.migration_roles = 'managed_owner'`); sqlState(err) != "42501" {
			t.Errorf("%s declared a migration principal: %v", who, err)
		}
	}
	if _, err := e.conn(t, "draqen_app", "draqen").Exec(ctx, `SET draqen.migration_roles = 'managed_owner'`); err != nil {
		t.Fatal(err)
	}
	if err := db.AssertRoleGraph(ctx, app); !errors.Is(err, db.ErrRoleViolation) {
		t.Fatalf("a session setting must not declare a principal: %v", err)
	}
	if _, err := su.Exec(ctx, `ALTER DATABASE draqen SET draqen.migration_roles = 'managed_owner'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.conn(t, "draqen_app", "draqen").Exec(ctx, `RESET draqen.migration_roles`); err != nil {
		t.Fatal(err)
	}
	if err := db.AssertRoleGraph(ctx, app); err != nil {
		t.Fatalf("a declared principal with the SET-only edge must pass: %v", err)
	}
	if _, err := su.Exec(ctx, `GRANT draqen_definer TO managed_owner WITH SET TRUE, INHERIT TRUE`); err != nil {
		t.Fatal(err)
	}
	if err := db.AssertRoleGraph(ctx, app); !errors.Is(err, db.ErrRoleViolation) {
		t.Fatalf("a declared principal with INHERIT must still be refused: %v", err)
	}
}
