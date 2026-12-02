//go:build dbtest

package security

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// jobsOpen: jobs is the table where the app role may update particular columns but never workspace_id, so a probe that only touches
// workspace_id is refused by the column privilege whatever the policy says (the old probe never reached the policy). An UPDATE also needs the
// SELECT policy of the rows it reads, so the leaking policy has to open reads too; the update probe must still report its own finding.
const jobsOpen = `ALTER POLICY ws_isolation ON public.jobs USING (true) WITH CHECK (true)`

// TestUpdateProbeCatchesWeakUpdatePolicyOnColumnTable: the policy model is bypassed on purpose, so only the behaviour can fail; the finding
// "tenant B updated" can only come from the new column-based update probe.
func TestUpdateProbeCatchesWeakUpdatePolicyOnColumnTable(t *testing.T) {
	policyAllow["public.jobs|*"] = "test: bypass the policy model"
	approvals["policyAllow:public.jobs|*"] = approval{"test", "2099-01-01", "", stillHolds}
	defer delete(policyAllow, "public.jobs|*")
	defer delete(approvals, "policyAllow:public.jobs|*")
	mustReport(t, mutated(t, jobsOpen), "public.jobs: tenant B updated")
}

// TestSilentSeedTurnsTheSuiteRed: a seed that reports success but stores nothing must never count as a covered table.
func TestSilentSeedTurnsTheSuiteRed(t *testing.T) {
	cases := []struct{ name, table string }{{"app-seeded", "public.usage_counters"}, {"owner-seeded", "public.rate_limit_buckets"}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sql := `CREATE FUNCTION public.swallow() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$; CREATE TRIGGER swallow BEFORE INSERT ON ` + c.table + ` FOR EACH ROW EXECUTE FUNCTION public.swallow()`
			mustReport(t, mutated(t, sql), c.table+": seed reported success but no row")
		})
	}
}

// TestSuppressedDeleteTurnsTheSuiteRed guards the delete control. Before it was added, the legacy check accepted a successful DELETE that
// affected zero rows, so this trigger made the full suite pass while no delete behavior had actually been exercised.
func TestSuppressedDeleteTurnsTheSuiteRed(t *testing.T) {
	const legacyOwns = 1
	legacyWouldAccept := func(n int64) bool { return n <= legacyOwns } // The former DELETE check after a nil error.
	if !legacyWouldAccept(0) {
		t.Fatal("legacy delete check no longer demonstrates the false pass")
	}
	sql := `CREATE FUNCTION public.swallow_delete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$; CREATE TRIGGER swallow_delete BEFORE DELETE ON public.usage_counters FOR EACH ROW EXECUTE FUNCTION public.swallow_delete()`
	mustReport(t, mutated(t, sql), "public.usage_counters: own-workspace control delete affected 0 rows")
}

// TestMutationIsRestoredOnTheSameClone: the structural findings of one table are red with the policy dropped and green again once it is put
// back, on one clone, so a red run is caused by the mutation. (The behavioural probes leave their fixture rows behind, so a second full run on
// the same clone is not meaningful: the suite assumes a fresh clone.)
func TestMutationIsRestoredOnTheSameClone(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	structure := func() []string {
		tabs, err := loadCatalog(context.Background(), e)
		if err != nil {
			t.Fatal(err)
		}
		tb, err := find(tabs, "public.usage_counters")
		if err != nil {
			t.Fatal(err)
		}
		return append(tb.structure(), rolePolicyFailures(tabs)...)
	}
	if f := structure(); len(f) > 0 {
		t.Fatalf("the control is not green: %v", f)
	}
	if err := e.owner(`DROP POLICY ws_isolation ON public.usage_counters`); err != nil {
		t.Fatal(err)
	}
	mustContain(t, structure(), "public.usage_counters: tenant table has no permissive policy applying to the app role")
	if err := e.owner(pol("ws_isolation", "public.usage_counters")); err != nil {
		t.Fatal(err)
	}
	if f := structure(); len(f) > 0 {
		t.Fatalf("still red after the policy was restored: %v", f)
	}
}

// TestAnyRefusedSeedFailsTheRun: zero tolerated seed failures. A constraint that refuses a row layout (SQLSTATE 23514) or a duplicate (23505)
// fails the run, whichever layout it is and whichever seed path wrote it.
func TestAnyRefusedSeedFailsTheRun(t *testing.T) {
	for name, c := range map[string][2]string{
		"check, app-seeded":    {`ALTER TABLE public.usage_counters ADD CONSTRAINT never_filled CHECK (limit_snapshot IS NULL)`, "public.usage_counters: cannot seed statement"},
		"unique, owner-seeded": {`CREATE UNIQUE INDEX one_plan ON public.rate_limit_overrides (workspace_id)`, "public.rate_limit_overrides: cannot seed statement"},
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); mustReport(t, mutated(t, c[0]), c[1]) })
	}
}
