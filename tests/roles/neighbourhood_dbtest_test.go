//go:build dbtest

package roles

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var allDraqenRoles = append(append([]string{"draqen_definer"}, runtimeRoles...), modeRoles...)

type graphProbe struct {
	t       *testing.T
	e       *env
	su, mig *pgx.Conn
	app     connQuerier
}

func newGraphProbe(t *testing.T) *graphProbe {
	e := setup(t)
	g := &graphProbe{t: t, e: e, su: e.conn(t, "postgres", "draqen"), mig: e.conn(t, "draqen_migrate", "draqen"), app: connQuerier{e.conn(t, "draqen_app", "draqen")}}
	g.exec(`CREATE ROLE outsider NOLOGIN`)
	return g
}

func (g *graphProbe) exec(sql string) {
	g.t.Helper()
	if _, err := g.su.Exec(context.Background(), sql); err != nil {
		g.t.Fatalf("%s: %v", sql, err)
	}
}

// refused: the script, ops.check_roles(true) and the process-start audit all refuse the current state.
func (g *graphProbe) refused(label string) {
	g.t.Helper()
	ctx := context.Background()
	if _, err := g.su.Exec(ctx, g.e.rolesScript(g.t), pgx.QueryExecModeSimpleProtocol); err == nil {
		g.t.Errorf("%s: the roles script accepted the state", label)
	}
	if _, err := g.mig.Exec(ctx, `SELECT ops.check_roles(true)`); sqlState(err) != "42501" {
		g.t.Errorf("%s: ops.check_roles(true): %v", label, err)
	}
	if err := db.AssertRoleGraph(ctx, g.app); !errors.Is(err, db.ErrRoleViolation) {
		g.t.Errorf("%s: the process-start audit: %v", label, err)
	}
}

func (g *graphProbe) clean(label string) {
	g.t.Helper()
	if _, err := g.mig.Exec(context.Background(), `SELECT ops.check_roles(true)`); err != nil {
		g.t.Fatalf("%s: not restored: %v", label, err)
	}
}

// An outsider as a member of EVERY draqen role, with every option mix, and attribute drift on every role: refused each time and clean after the repair.
// A role cannot be granted to PUBLIC.
func TestNeighbourhoodOfTheRoleGraphIsClosed(t *testing.T) {
	g := newGraphProbe(t)
	for _, role := range allDraqenRoles {
		for _, opt := range []string{"SET TRUE, INHERIT FALSE, ADMIN FALSE", "SET TRUE, INHERIT TRUE", "SET FALSE, INHERIT TRUE", "SET FALSE, INHERIT FALSE, ADMIN TRUE"} {
			label := fmt.Sprintf("outsider in %s (%s)", role, opt)
			g.exec(fmt.Sprintf(`GRANT %s TO outsider WITH %s`, role, opt))
			g.refused(label)
			g.exec(fmt.Sprintf(`REVOKE %s FROM outsider`, role))
			g.clean(label)
		}
		if _, err := g.su.Exec(context.Background(), fmt.Sprintf(`GRANT %s TO PUBLIC`, role)); err == nil {
			t.Errorf("%s was granted to PUBLIC", role)
		}
	}
	for _, role := range allDraqenRoles {
		for _, attr := range []string{"SUPERUSER", "BYPASSRLS", "CREATEROLE", "CREATEDB", "REPLICATION"} {
			g.exec(fmt.Sprintf(`ALTER ROLE %s %s`, role, attr))
			g.refused(role + " " + attr)
			g.exec(fmt.Sprintf(`ALTER ROLE %s NO%s`, role, attr))
			g.clean(role + " " + attr)
		}
	}
	for role, flip := range map[string][2]string{"draqen_definer": {"LOGIN", "NOLOGIN"}, "draqen_bulk_import": {"LOGIN", "NOLOGIN"}, "draqen_system": {"INHERIT", "NOINHERIT"},
		"draqen_worker": {"INHERIT", "NOINHERIT"}, "draqen_app": {"NOLOGIN", "LOGIN"}} {
		g.exec(fmt.Sprintf(`ALTER ROLE %s %s`, role, flip[0]))
		g.refused(role + " " + flip[0])
		g.exec(fmt.Sprintf(`ALTER ROLE %s %s`, role, flip[1]))
		g.clean(role + " " + flip[0])
	}
}

// Drift after the bootstrap ran once: owners of definer functions and views, their ACL and search_path, and default privileges. The migration cannot see
// these on a no-op run; the process-start audit does.
func TestDefinerOwnershipAndDefaultPrivilegeDriftIsCaught(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	su, app := e.conn(t, "postgres", "draqen"), connQuerier{e.conn(t, "draqen_app", "draqen")}
	if err := db.AssertRoleGraph(ctx, app); err != nil {
		t.Fatalf("clean state: %v", err)
	}
	fns := []string{"app.set_context(uuid, uuid, text, text, uuid, boolean)", "ops.next_sync_id(int)", "audit.write(text, text, text, text, uuid, jsonb)",
		"ops.system_job_payload(uuid, text)", "ops.claim_job_by_id(uuid, text, timestamptz, timestamptz)", "ops.system_outbox_envelope(uuid, timestamptz)"}
	cases := []struct{ name, bad, fix string }{
		{"view owner", `ALTER VIEW feature_flags_effective OWNER TO draqen_migrate`, `ALTER VIEW feature_flags_effective OWNER TO draqen_definer`},
		{"second view owner", `ALTER VIEW instance_config_public OWNER TO postgres`, `ALTER VIEW instance_config_public OWNER TO draqen_definer`},
		{"default privileges for PUBLIC in a draqen schema", `ALTER DEFAULT PRIVILEGES IN SCHEMA app GRANT EXECUTE ON FUNCTIONS TO PUBLIC`, `ALTER DEFAULT PRIVILEGES IN SCHEMA app REVOKE EXECUTE ON FUNCTIONS FROM PUBLIC`},
		{"default privileges for a draqen role by the migration role", `ALTER DEFAULT PRIVILEGES FOR ROLE draqen_migrate GRANT SELECT ON TABLES TO draqen_system`, `ALTER DEFAULT PRIVILEGES FOR ROLE draqen_migrate REVOKE SELECT ON TABLES FROM draqen_system`},
	}
	for _, f := range fns {
		cases = append(cases,
			struct{ name, bad, fix string }{f + " owner", `ALTER FUNCTION ` + f + ` OWNER TO draqen_migrate`, `ALTER FUNCTION ` + f + ` OWNER TO draqen_definer`},
			struct{ name, bad, fix string }{f + " PUBLIC EXECUTE", `GRANT EXECUTE ON FUNCTION ` + f + ` TO PUBLIC`, `REVOKE EXECUTE ON FUNCTION ` + f + ` FROM PUBLIC`},
			struct{ name, bad, fix string }{f + " search_path", `ALTER FUNCTION ` + f + ` RESET search_path`, `ALTER FUNCTION ` + f + ` SET search_path = pg_catalog`})
	}
	for _, c := range cases {
		if _, err := su.Exec(ctx, c.bad); err != nil {
			t.Errorf("%s: cannot apply: %v", c.name, err)
			continue
		}
		if err := db.AssertRoleGraph(ctx, app); !errors.Is(err, db.ErrRoleViolation) {
			t.Errorf("%s: the process-start audit accepted the drift: %v", c.name, err)
		}
		if _, err := su.Exec(ctx, c.fix); err != nil {
			t.Fatalf("%s: restore: %v", c.name, err)
		}
		if err := db.AssertRoleGraph(ctx, app); err != nil {
			t.Fatalf("%s: not restored: %v", c.name, err)
		}
	}
}
