//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

func TestRoleBootstrapCreatesExactRolesAndIsIdempotent(t *testing.T) {
	b := newBootEnv(t)
	ctx := context.Background()
	if err := migrate.Roles(ctx, b.params("boot")); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, r := range []string{"draqen_app", "draqen_authn", "draqen_public", "draqen_reporting"} {
		want = append(want, r+" login=true inherit=true super=false createrole=false createdb=false repl=false bypass=false")
	}
	for _, r := range []string{"draqen_system", "draqen_worker", "draqen_rollup", "draqen_instance"} {
		want = append(want, r+" login=true inherit=false super=false createrole=false createdb=false repl=false bypass=false")
	}
	for _, r := range []string{"draqen_bulk_import", "draqen_definer", "draqen_security_assign", "draqen_security_override", "draqen_support_access"} {
		want = append(want, r+" login=false inherit=true super=false createrole=false createdb=false repl=false bypass=false")
	}
	got := b.catalog(t)
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in\n%s", w, got)
		}
	}
	if strings.Count(got, "bypass=true") != 0 || strings.Count(got, "draqen_") < len(want) {
		t.Errorf("unexpected catalogue:\n%s", got)
	}
	for _, r := range loginRoles {
		if err := b.canLogin(r); err != nil {
			t.Errorf("%s cannot log in with its resolved secret: %v", r, err)
		}
	}
	if err := migrate.Roles(ctx, b.params("boot")); err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if again := b.catalog(t); again != got {
		t.Errorf("a rerun changed the catalogue:\n%s\n--- was ---\n%s", again, got)
	}
	if err := b.canLogin("draqen_app"); err != nil {
		t.Errorf("credentials lost on rerun: %v", err)
	}
}

func TestRoleBootstrapReportsAttributeDriftAndNeverAlters(t *testing.T) {
	b := newBootEnv(t)
	ctx := context.Background()
	if err := migrate.Roles(ctx, b.params("boot")); err != nil {
		t.Fatal(err)
	}
	su := b.conn(t, "postgres", "draqen")
	for _, bad := range []string{`ALTER ROLE draqen_app BYPASSRLS`, `ALTER ROLE draqen_definer LOGIN`, `ALTER ROLE draqen_system INHERIT`, `ALTER ROLE draqen_public CREATEDB`} {
		before := b.catalog(t)
		if _, err := su.Exec(ctx, bad); err != nil {
			t.Fatal(err)
		}
		re := wantCode(t, migrate.Roles(ctx, b.params("boot")), "script")
		if !strings.Contains(re.Error(), "draqen_roles: existing roles with the wrong attributes") || !strings.Contains(re.Error(), "42501") {
			t.Errorf("%s: %v", bad, re)
		}
		if b.catalog(t) == before {
			t.Errorf("%s: the bootstrap silently corrected a role", bad)
		}
		fix := map[string]string{"BYPASSRLS": `ALTER ROLE draqen_app NOBYPASSRLS`, "LOGIN": `ALTER ROLE draqen_definer NOLOGIN`,
			"INHERIT": `ALTER ROLE draqen_system NOINHERIT`, "CREATEDB": `ALTER ROLE draqen_public NOCREATEDB`}[bad[strings.LastIndex(bad, " ")+1:]]
		if _, err := su.Exec(ctx, fix); err != nil {
			t.Fatal(err)
		}
		if err := migrate.Roles(ctx, b.params("boot")); err != nil {
			t.Fatalf("%s: after the operator fixed it: %v", bad, err)
		}
	}
}

func TestRoleBootstrapRefusesRuntimeRolesAndOrdinaryLogins(t *testing.T) {
	b := newBootEnv(t)
	ctx := context.Background()
	if err := migrate.Roles(ctx, b.params("boot")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.conn(t, "postgres", "draqen").Exec(ctx, fmt.Sprintf(`CREATE ROLE plain LOGIN PASSWORD '%s'`, b.pw)); err != nil {
		t.Fatal(err)
	}
	for _, r := range append(append([]string{}, loginRoles...), "plain") {
		p := b.params(r)
		if r != "plain" {
			p.DSN = fmt.Sprintf("postgres://%s:%s@%s/draqen?sslmode=disable", r, b.secret[r], b.addr)
		}
		before := b.catalog(t)
		_ = wantCode(t, migrate.Roles(ctx, p), "principal")
		if b.catalog(t) != before {
			t.Errorf("%s changed the catalogue", r)
		}
	}
}
