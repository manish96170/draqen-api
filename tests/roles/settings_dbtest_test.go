//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

var settingChecks = append(append([]sCheck{}, structural...),
	sCheck{"GUC states: bare, empty, A and B (app and system)", gucStatesCheck},
	sCheck{"tenant writes under RLS and column grants", tenantWritesCheck},
	sCheck{"registry is read-only to tenants and closed to the system role", registryCheck},
	sCheck{"constraints and the type, scope and lock trigger", constraintsCheck})

// F00-U96: every property of the two tables on the real roles and the real migration tree.
func TestSettingsTables(t *testing.T) {
	e := setup(t)
	e.seed(t)
	for _, c := range settingChecks {
		if msg := c.run(e, t); msg != "" {
			t.Errorf("%s: %s", c.name, msg)
		}
	}
	for _, rel := range []string{"settings", "setting_defs"} {
		for _, r := range column(t, e, `SELECT rolname FROM pg_roles WHERE rolname LIKE 'draqen\_%' AND rolname NOT IN ('draqen_migrate', 'draqen_owner')`) {
			if g := effective(e, t, r, rel); g != "" {
				t.Logf("GRANT %-14s %-13s %s", r, rel, g)
			}
		}
	}
}

// The second apply of the whole tree changes nothing, and the new file is recorded once.
func TestSettingsSecondApplyIsNoop(t *testing.T) {
	e := setup(t)
	if n := e.migrateUp(t); n != 0 {
		t.Fatalf("second apply ran %d files", n)
	}
	n := column(t, e, `SELECT version::text FROM platform.schema_migrations WHERE version = 20260101000600`)
	if len(n) != 1 {
		t.Fatalf("the settings migration is recorded %d times", len(n))
	}
}

// Self-test (RULE 53): each mutation weakens one guard of the migration; the checks must fail for it and pass again after the repair.
func TestSettingsChecksKillMutations(t *testing.T) {
	e := setup(t)
	e.seed(t)
	su := e.conn(t, "postgres", "draqen")
	if bad := runChecks(e, t, settingChecks); len(bad) != 0 {
		t.Fatalf("the checks fail on the unmodified schema: %v", bad)
	}
	survivors := 0
	def := scalarOf(e, t, `SELECT pg_get_functiondef('settings_guard()'::regprocedure)`)
	for _, m := range settingMutations {
		if _, err := su.Exec(context.Background(), m.brk, simple); err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
		bad := runChecks(e, t, settingChecks)
		if m.fix == restoreGuard {
			m.fix = def
		}
		if _, err := su.Exec(context.Background(), m.fix, simple); err != nil {
			t.Fatalf("repair of %s: %v", m.name, err)
		}
		if len(bad) == 0 {
			survivors++
			t.Errorf("SURVIVED %s", m.name)
			continue
		}
		t.Logf("KILLED %-46s by %d check(s), first: %.70s", m.name, len(bad), strings.SplitN(bad[0], ":", 2)[0])
	}
	if bad := runChecks(e, t, settingChecks); len(bad) != 0 {
		t.Fatalf("schema not restored: %v", bad)
	}
	t.Logf("%d mutations, %d survivors", len(settingMutations), survivors)
}
