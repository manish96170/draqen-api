//go:build dbtest

package security

import (
	"context"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

const using = `workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid`

func newTenantTable(name, force, policy string) string {
	return `CREATE TABLE public.` + name + ` (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), workspace_id uuid NOT NULL);
ALTER TABLE public.` + name + ` ENABLE ROW LEVEL SECURITY; ` + force + policy
}

// TestSuiteFailsOnInjectedTenantBugs: each owner step plants one tenant bug into a fresh clone; the suite must then report it.
func TestSuiteFailsOnInjectedTenantBugs(t *testing.T) {
	forced := `ALTER TABLE public.%s FORCE ROW LEVEL SECURITY; `
	cases := []struct{ name, sql, want string }{
		{"table without FORCE", newTenantTable("t_noforce", "", `CREATE POLICY p ON public.t_noforce USING (`+using+`) WITH CHECK (`+using+`)`), "t_noforce: FORCE ROW LEVEL SECURITY is missing"},
		{"partition without FORCE", `ALTER TABLE public.change_log_default NO FORCE ROW LEVEL SECURITY`, "change_log_default: FORCE ROW LEVEL SECURITY is missing"},
		{"partition without RLS", `CREATE TABLE public.outbox_2030_01 PARTITION OF public.outbox FOR VALUES FROM ('2030-01-01 00:00:00+00') TO ('2030-02-01 00:00:00+00')`, "outbox_2030_01: row level security is not enabled"},
		{"policy without WITH CHECK", `DROP POLICY ws_isolation ON public.workspace_sync; CREATE POLICY ws_isolation ON public.workspace_sync USING (` + using + `)`, "workspace_sync: policy has no WITH CHECK"},
		{"WITH CHECK (true)", `DROP POLICY ws_isolation ON public.change_log; CREATE POLICY ws_isolation ON public.change_log USING (` + using + `) WITH CHECK (true)`, "change_log: foreign insert was not refused"},
		{"USING (true)", `DROP POLICY ws_isolation ON public.audit_payloads; CREATE POLICY ws_isolation ON public.audit_payloads USING (true) WITH CHECK (` + using + `)`, "audit_payloads: tenant B reads"},
		{"open policy on a partition", `CREATE POLICY open ON public.change_log_default USING (true) WITH CHECK (true)`, "change_log_default: policy USING does not test app.workspace_id"},
		{"tenant table the suite cannot cover", `CREATE TABLE public.t_weird (workspace_id uuid NOT NULL, p point NOT NULL); ALTER TABLE public.t_weird ENABLE ROW LEVEL SECURITY; ` +
			strings.Replace(forced, "%s", "t_weird", 1) + `CREATE POLICY p ON public.t_weird USING (` + using + `) WITH CHECK (` + using + `)`, "t_weird: no generator"},
		{"table neither covered nor listed", `CREATE TABLE public.t_mystery (id int)`, "t_mystery: relation has no workspace_id and is not listed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, e := newEnv(t, testkit.Options{})
			_ = e.owner(c.sql) // the testkit refuses some of these itself (FORCE check); the change is committed first and the suite must refuse too
			r := runSuite(context.Background(), e)
			for _, f := range r.fails {
				if strings.Contains(f, c.want) {
					return
				}
			}
			t.Fatalf("suite did not report %q; failures: %v", c.want, r.fails)
		})
	}
}

func TestSuiteRefusesEmptyDatabase(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	_ = e.owner(`DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
	if r := runSuite(context.Background(), e); len(r.fails) == 0 {
		t.Fatalf("a run that found no tenant table must fail: %s", r)
	}
}
