//go:build dbtest

package roles

import (
	"context"
	"os"
	"strings"
	"testing"
)

const instanceGrantFile = "/db/migrations/billing/20261218020100_instance_health_state_console_grant.sql"

// F25-instance-role: the console role draqen_instance reads instance_health_state and nothing else of the instance tables, and no tenant table.
func TestInstanceRoleReadsHealthStateOnly(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(ctx, `INSERT INTO instance_health_state (component, status) VALUES ('db', 'ok') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	in := e.conn(t, "draqen_instance", "draqen")
	if _, err := in.Exec(ctx, `SELECT component, status, detail, since, checked_at FROM instance_health_state`); err != nil {
		t.Errorf("draqen_instance SELECT: %v", err)
	}
	for _, q := range []string{
		`INSERT INTO instance_health_state (component, status) VALUES ('queue', 'ok')`,
		`UPDATE instance_health_state SET status = 'down'`,
		`DELETE FROM instance_health_state`,
		`TRUNCATE instance_health_state`,
	} {
		if _, err := in.Exec(ctx, q); sqlState(err) != "42501" {
			t.Errorf("draqen_instance %q: %v, want 42501", q, err)
		}
	}
	rows := column(t, e, `SELECT c.oid::regclass::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
	  WHERE c.relkind IN ('r', 'p', 'v', 'm') AND n.nspname = 'public' AND c.relname <> 'instance_health_state'
	    AND has_any_column_privilege('draqen_instance', c.oid, 'SELECT,INSERT,UPDATE,REFERENCES')
	  ORDER BY 1`)
	if len(rows) != 0 {
		t.Errorf("draqen_instance holds privileges on %v", rows)
	}
	for _, tb := range []string{"workspaces", "users", "audit_log", "jobs"} {
		if _, err := in.Exec(ctx, "SELECT 1 FROM "+tb+" LIMIT 1"); sqlState(err) != "42501" {
			t.Errorf("draqen_instance SELECT %s: %v, want 42501", tb, err)
		}
	}
}

// The grant file is a no-op on a database without the role (a managed cluster that has not run the role script yet).
func TestInstanceGrantSkipsWhenTheRoleIsAbsent(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	b, err := os.ReadFile(root + instanceGrantFile)
	if err != nil {
		t.Fatal(err)
	}
	var body []string
	for _, l := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(l, "--") {
			body = append(body, l)
		}
	}
	if _, err := su.Exec(ctx, `REVOKE SELECT ON instance_health_state FROM draqen_instance`); err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(ctx, `ALTER ROLE draqen_instance RENAME TO draqen_instance_away`); err != nil {
		t.Fatal(err)
	}
	_, runErr := su.Exec(ctx, strings.Join(body, "\n"))
	if _, err := su.Exec(ctx, `ALTER ROLE draqen_instance_away RENAME TO draqen_instance`); err != nil {
		t.Fatal(err)
	}
	if runErr != nil {
		t.Fatalf("grant with the role absent: %v", runErr)
	}
	if got := column(t, e, `SELECT has_table_privilege('draqen_instance', 'instance_health_state', 'SELECT')::text`); got[0] != "false" {
		t.Errorf("the grant ran for an absent role: %v", got)
	}
	if _, err := su.Exec(ctx, strings.Join(body, "\n")); err != nil {
		t.Fatal(err)
	}
	if got := column(t, e, `SELECT has_table_privilege('draqen_instance', 'instance_health_state', 'SELECT')::text`); got[0] != "true" {
		t.Errorf("the grant did not apply with the role present: %v", got)
	}
}
