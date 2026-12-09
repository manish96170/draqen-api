//go:build dbtest

package roles

import (
	"context"
	"crypto/md5"
	_ "embed"
	"strings"
	"testing"

	"github.com/google/uuid"
)

//go:embed testdata/identity_fixture.sql
var identityFixture string

// atoms of the fixture: a protected internal-only atom, an atom for every member type, a pattern row, an instance atom and a baseline atom.
const identityAtoms = `INSERT INTO permission_atoms (atom, kind, pattern_regex, referent, is_baseline, is_instance, allowed_member_types, applicable_scopes, api_scope, is_protected, audit_level, since_version) VALUES
 ('role.manage', 'static', NULL, NULL, false, false, '{internal}', '{workspace,team}', 'admin', true, 'security', '1.0'),
 ('issue.read', 'static', NULL, NULL, false, false, '{internal,customer,guest}', '{workspace,team,project}', 'read', false, 'none', '1.0'),
 ('comment.create.internal', 'static', NULL, NULL, false, false, '{internal}', '{workspace}', 'write', false, 'none', '1.0'),
 ('field.<key>.edit', 'pattern', '^field\.([a-z][a-z0-9_]{0,62}|\*)\.edit$', 'custom_field_defs', false, false, '{internal,customer}', '{workspace,issue_type}', 'write', false, 'none', '1.0'),
 ('instance.console.access', 'static', NULL, NULL, false, true, '{internal}', '{workspace}', 'admin', false, 'security', '1.0'),
 ('me.profile.edit', 'static', NULL, NULL, true, false, '{internal,customer,guest}', '{workspace}', 'read', false, 'none', '1.0')`

// idFixture creates the permission atoms and one coherent identity workspace for each of wsA and wsB (as the superuser, which bypasses RLS but not triggers or keys).
func (e *env) idFixture(t testing.TB) {
	t.Helper()
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(context.Background(), `DELETE FROM workspaces WHERE slug LIKE 'seed-%'`); err != nil {
		t.Fatalf("unseed: %v", err)
	}
	if _, err := su.Exec(context.Background(), identityAtoms); err != nil {
		t.Fatalf("atoms: %v", err)
	}
	for _, ws := range []uuid.UUID{wsA, wsB} {
		if _, err := su.Exec(context.Background(), strings.ReplaceAll(identityFixture, ":WS:", ws.String())); err != nil {
			t.Fatalf("fixture %s: %v", ws, err)
		}
	}
}

// idOf is md5(ws || tag)::uuid of the fixture SQL.
func idOf(ws uuid.UUID, tag string) uuid.UUID {
	sum := md5.Sum([]byte(ws.String() + tag))
	u, _ := uuid.FromBytes(sum[:])
	return u
}
