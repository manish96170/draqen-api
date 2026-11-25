//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// B02: the contract reads policy expressions, the definer's body, search_path, owner and grants and partition privileges; each mutant is refused.
func TestF46RoleContractRejectsHostileSetups(t *testing.T) {
	for name, sql := range map[string]string{
		"broad update policy":      `ALTER POLICY system_upd ON outbox USING (true) WITH CHECK (true)`,
		"broad insert policy":      `ALTER POLICY system_ins ON outbox WITH CHECK (true)`,
		"broad inbox policy":       `ALTER POLICY system_sel ON consumer_inbox USING (true)`,
		"extra permissive policy":  `CREATE POLICY sys_any ON outbox FOR UPDATE TO PUBLIC USING (true)`,
		"definer without null":     `CREATE OR REPLACE FUNCTION ops.system_outbox_envelope(p_id uuid, p_at timestamptz) RETURNS jsonb LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$ SELECT envelope FROM public.outbox WHERE id = p_id AND created_at = p_at $f$`,
		"definer open search path": `CREATE OR REPLACE FUNCTION ops.system_outbox_envelope(p_id uuid, p_at timestamptz) RETURNS jsonb LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public AS $f$ SELECT envelope FROM public.outbox WHERE id = p_id AND created_at = p_at AND workspace_id IS NULL $f$`,
		"public execute":           `GRANT EXECUTE ON FUNCTION ops.system_outbox_envelope(uuid, timestamptz) TO PUBLIC`,
		"app execute":              `GRANT EXECUTE ON FUNCTION ops.system_outbox_envelope(uuid, timestamptz) TO draqen_app`,
		"system delete":            `GRANT DELETE ON outbox TO draqen_system`,
		"system truncate inbox":    `GRANT TRUNCATE ON consumer_inbox TO draqen_system`,
		"app delete":               `GRANT DELETE ON outbox TO draqen_app`,
		"partition select":         `GRANT SELECT ON outbox_default TO draqen_system`,
		"partition app update":     `GRANT UPDATE (relayed_at) ON outbox_default TO draqen_app`,
		"inbox partition insert":   `GRANT INSERT ON consumer_inbox_default TO draqen_system`,
	} {
		e := startPG(t)
		if _, err := e.admin.Exec(context.Background(), sql); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := check(t, e); err == nil {
			t.Errorf("%s: contract accepted it", name)
		}
	}
}

// Effects on the real roles: the application role sees and changes only its workspace; the system role cannot read an envelope or change
// a tenant row, directly or through the definer.
func TestF46RealRolesTenantBoundary(t *testing.T) {
	e := startPG(t)
	a, b := uuid.New(), uuid.New()
	seed(t, e.admin, a, 1, 1, "events-rules")
	seed(t, e.admin, b, 1, 1, "events-rules")
	ctx := context.Background()
	app, err := pgx.Connect(ctx, e.app)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(ctx)
	sys, err := pgx.Connect(ctx, e.sys)
	if err != nil {
		t.Fatal(err)
	}
	defer sys.Close(ctx)
	if _, err := app.Exec(ctx, "SELECT set_config('app.workspace_id', $1, false)", a.String()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := app.QueryRow(ctx, "SELECT count(*) FROM outbox WHERE workspace_id = $1", b).Scan(&n); err != nil || n != 0 {
		t.Fatalf("app sees another workspace: n=%d err=%v", n, err)
	}
	if tag, err := app.Exec(ctx, "UPDATE outbox SET attempts = 9 WHERE workspace_id = $1", b); err != nil || tag.RowsAffected() != 0 {
		t.Fatalf("app updated another workspace: %v %v", tag, err)
	}
	var pe *pgconn.PgError
	if _, err := sys.Exec(ctx, "SELECT envelope FROM outbox"); !errors.As(err, &pe) || pe.Code != "42501" {
		t.Fatalf("system read an envelope: %v", err)
	}
	if tag, err := sys.Exec(ctx, "UPDATE outbox SET attempts = 9 WHERE workspace_id = $1", a); err != nil && !errors.As(err, &pe) || err == nil && tag.RowsAffected() != 0 {
		t.Fatalf("system changed a tenant row: %v %v", tag, err)
	}
	var env []byte
	if err := sys.QueryRow(ctx, "SELECT ops.system_outbox_envelope(id, created_at) FROM (SELECT id, created_at FROM outbox_default LIMIT 1) x").Scan(&env); err == nil && env != nil {
		t.Fatal("definer returned a tenant envelope")
	}
}

// A broad permissive policy is accepted only when a restrictive policy pins the same command to instance rows (the shape of the roles migration).
func TestF46bRestrictivePinNarrowsABroadPolicy(t *testing.T) {
	e := startPG(t)
	ctx := context.Background()
	if _, err := e.admin.Exec(ctx, `ALTER POLICY system_upd ON outbox USING (true) WITH CHECK (true)`); err != nil {
		t.Fatal(err)
	}
	if err := check(t, e); err == nil {
		t.Fatal("a broad UPDATE policy was accepted")
	}
	if _, err := e.admin.Exec(ctx, `CREATE POLICY pin ON outbox AS RESTRICTIVE FOR UPDATE TO draqen_system USING (workspace_id IS NULL) WITH CHECK (workspace_id IS NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := check(t, e); err != nil {
		t.Fatalf("a pinned restrictive policy must narrow it: %v", err)
	}
}
