//go:build dbtest

package db

import (
	"context"
	"os"
	"strings"
	"testing"
)

// The deploy/sql/neon_roles.sql fixture is the role shape AssertRoles accepts; each Neon-specific privilege error is refused.
func TestNeonRolesFixture(t *testing.T) {
	admin, _ := startPG(t)
	ctx := context.Background()
	fx, err := os.ReadFile("../../../deploy/sql/neon_roles.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "DROP OWNED BY draqen_app; DROP ROLE draqen_app"); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, string(fx)); err != nil {
		t.Fatalf("fixture: sqlstate %q", sqlState(err))
	}
	if err := AssertRoles(ctx, admin); err != nil {
		t.Fatalf("fixture must pass: %v", err)
	}
	for _, c := range []struct{ bad, undo string }{
		{"ALTER ROLE draqen_app BYPASSRLS", "ALTER ROLE draqen_app NOBYPASSRLS"},
		{"GRANT neon_superuser TO draqen_app", "REVOKE neon_superuser FROM draqen_app"},
		{"ALTER ROLE draqen_system BYPASSRLS", "ALTER ROLE draqen_system NOBYPASSRLS"},
		{"ALTER ROLE draqen_app SUPERUSER", "ALTER ROLE draqen_app NOSUPERUSER"},
	} {
		if _, err := admin.Exec(ctx, c.bad); err != nil {
			t.Fatal(err)
		}
		if err := AssertRoles(ctx, admin); err == nil || !strings.Contains(err.Error(), ErrRoleViolation.Error()) {
			t.Errorf("%s: not refused: %v", c.bad, err)
		}
		if _, err := admin.Exec(ctx, c.undo); err != nil {
			t.Fatal(err)
		}
	}
	if err := AssertRoles(ctx, admin); err != nil {
		t.Fatalf("after undo: %v", err)
	}
}
