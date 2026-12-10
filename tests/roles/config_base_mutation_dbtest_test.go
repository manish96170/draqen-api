//go:build dbtest

package roles

import "testing"

// Mutations of the RLS state: a table without FORCE, a missing tenant policy and a widened policy are each found by configRLSProblems.
func TestConfigRLSMutationsAreCaught(t *testing.T) {
	for _, brk := range []string{
		`ALTER TABLE terminology NO FORCE ROW LEVEL SECURITY`,
		`ALTER TABLE branding DISABLE ROW LEVEL SECURITY`,
		`DROP POLICY ws_isolation ON user_prefs`,
		`DROP POLICY ws_isolation ON workflow_gates; CREATE POLICY ws_isolation ON workflow_gates USING (true)`,
		`CREATE POLICY extra ON blueprints FOR SELECT TO draqen_app USING (workspace_id IS NULL)`,
	} {
		e := setup(t)
		if p := configRLSProblems(t, e); len(p) != 0 {
			t.Fatalf("dirty before the mutation: %v", p)
		}
		if _, err := e.conn(t, "postgres", "draqen").Exec(bg(), brk); err != nil {
			t.Fatalf("%s: %v", brk, err)
		}
		if len(configRLSProblems(t, e)) == 0 {
			t.Errorf("mutation %q was not caught", brk)
		}
	}
}

// A second migrate run applies nothing, and the module holds the ten expand files of the unit and nothing else.
func TestConfigMigrationsAreIdempotentAndExpandOnly(t *testing.T) {
	e := setup(t)
	if n := e.migrateUp(t); n != 0 {
		t.Errorf("the second run applied %d files", n)
	}
	if got := column(t, e, `SELECT phase || ':' || count(*) FROM platform.schema_migrations WHERE module = 'config' GROUP BY phase`); len(got) != 1 || got[0] != "expand:10" {
		t.Errorf("config migrations: %v", got)
	}
}
