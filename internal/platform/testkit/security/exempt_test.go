//go:build dbtest

package security

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// mutated runs the suite on a fresh clone after one owner step; the failures are what the mutation made the suite report.
func mutated(t *testing.T, sql string) report {
	t.Helper()
	_, e := newEnv(t, testkit.Options{})
	if sql != "" {
		// the testkit refuses a missing FORCE itself after the statement is committed; the suite must refuse it too
		if err := e.owner(sql); err != nil && !strings.Contains(err.Error(), "without FORCE ROW LEVEL SECURITY") {
			t.Fatalf("mutation did not apply: %v", err)
		}
	}
	return runSuite(context.Background(), e)
}

// listed returns what the approval rules alone report on a fresh clone (no probing, so cheap).
func listed(t *testing.T, e env) []string {
	t.Helper()
	tabs, err := loadCatalog(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	return listFailures(context.Background(), e, tabs)
}

func mustContain(t *testing.T, got []string, want string) {
	t.Helper()
	if !strings.Contains(strings.Join(got, "\n"), want) {
		t.Fatalf("did not report %q: %v", want, got)
	}
}

// staticMutated applies one owner step to a fresh clone and returns the catalogue-only findings (structure, role pins, approvals and removal
// tests, inventories), without the behavioural probes: the cheap proof for a property that no probe adds to (the end-to-end sweeps stay in
// TestR2Mutations and TestSuiteFailsOnInjectedTenantBugs, one per class).
func staticMutated(t *testing.T, sql string) []string {
	t.Helper()
	_, e := newEnv(t, testkit.Options{})
	if err := e.owner(sql); err != nil && !strings.Contains(err.Error(), "without FORCE ROW LEVEL SECURITY") {
		t.Fatalf("mutation did not apply: %v", err)
	}
	ctx := context.Background()
	tabs, err := loadCatalog(ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	f := append(listFailures(ctx, e, tabs), rolePolicyFailures(tabs)...)
	for _, tb := range tabs {
		if tb.Tenant {
			f = append(f, tb.structure()...)
		}
	}
	inv, err := inventoryFailures(ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	return append(f, inv...)
}

func mustReport(t *testing.T, r report, want string) {
	t.Helper()
	if !strings.Contains(strings.Join(r.fails, "\n"), want) {
		t.Fatalf("suite did not report %q: %s; failures: %v", want, r, r.fails)
	}
}

// TestExemptionNeedsAllFourFields: an exemption (here a fixture relation) without a reason, an owner, a live expiry or a removal test fails
// the run, whichever field is missing; the same entry with all four passes.
func TestExemptionNeedsAllFourFields(t *testing.T) {
	const name = "public.review_global"
	good := approval{"F00", "2099-01-01", "id:uuid,label:text", stillHolds}
	cases := []struct {
		name, reason string
		a            approval
		want         string
	}{
		{"no reason", " ", good, "exempt entry public.review_global has no reason"},
		{"no owner", "global label table", approval{" ", good.expires, good.cols, stillHolds}, "needs a live approval"},
		{"no expiry", "global label table", approval{good.owner, "", good.cols, stillHolds}, "needs a live approval"},
		{"expired date", "global label table", approval{good.owner, "2020-01-01", good.cols, stillHolds}, "needs a live approval"},
		{"event without a unit", "global label table", approval{good.owner, "when ", good.cols, stillHolds}, "needs a live approval"},
		{"no removal test", "global label table", approval{good.owner, good.expires, good.cols, nil}, "needs a live approval"},
		{"removal test fails", "global label table", approval{good.owner, good.expires, good.cols, func(context.Context, env, []table) error { return errors.New("reason gone") }},
			"removal test of exempt:public.review_global fails, the reason no longer holds: reason gone"},
	}
	_, e := newEnv(t, testkit.Options{})
	if err := e.owner(`CREATE TABLE public.review_global (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), label text NOT NULL DEFAULT '')`); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		exempt[name], approvals["exempt:"+name] = c.reason, c.a
		mustContain(t, listed(t, e), c.want)
		delete(exempt, name)
		delete(approvals, "exempt:"+name)
	}
	exempt[name], approvals["exempt:"+name] = "global label table", good
	defer delete(exempt, name)
	defer delete(approvals, "exempt:"+name)
	if r := runSuite(context.Background(), e); len(r.fails) > 0 {
		t.Fatalf("a complete exemption must pass: %v", r.fails)
	}
}

// TestRemovalTestsFireWhenTheReasonEnds: each reviewed exemption fails the run as soon as its reason no longer holds.
func TestRemovalTestsFireWhenTheReasonEnds(t *testing.T) {
	cases := []struct{ name, sql, want string }{
		{"system role gains a privilege on rate_limit_buckets", `GRANT SELECT ON public.rate_limit_buckets TO draqen_system`,
			"removal test of inertPolicy:public.rate_limit_buckets|system_buckets fails, the reason no longer holds: draqen_system gained a privilege"},
		{"system role gains a column privilege on rate_limit_buckets", `GRANT UPDATE (level) ON public.rate_limit_buckets TO draqen_system`, "draqen_system gained a privilege"},
		{"app role gains a privilege on rate_limit_buckets", `GRANT SELECT ON public.rate_limit_buckets TO draqen_app`, "the app role gained a privilege on public.rate_limit_buckets"},
		{"tenant-facing app policy appears on rate_limit_buckets", `CREATE POLICY tenant_read ON public.rate_limit_buckets FOR SELECT TO draqen_app USING (true)`, "a tenant-facing policy appeared on public.rate_limit_buckets"},
		{"the inert policy is dropped", `DROP POLICY system_buckets ON public.rate_limit_buckets`, "policy system_buckets is gone: remove the entry"},
		{"a registry gains a tenant policy", `ALTER TABLE public.plans ENABLE ROW LEVEL SECURITY; CREATE POLICY p ON public.plans USING (true)`,
			"removal test of exempt:public.plans fails, the reason no longer holds: public.plans gained row level security or a tenant policy"},
		{"a registry gains a tenant column", `ALTER TABLE public.job_kinds ADD COLUMN workspace_id uuid; ALTER TABLE public.job_kinds ENABLE ROW LEVEL SECURITY; ALTER TABLE public.job_kinds FORCE ROW LEVEL SECURITY; ` + pol("ws_isolation", "public.job_kinds"), "removal test of exempt:public.job_kinds fails, the reason no longer holds: public.job_kinds gained a workspace_id column"},
		{"the app role gains a write on a registry", `GRANT INSERT ON public.plans TO draqen_app`, "public.plans: the app role gained a write privilege"},
		{"the app role gains INSERT on an owner-seeded table", `GRANT INSERT ON public.daily_job_runs TO draqen_app`,
			"removal test of seedPlan:public.daily_job_runs fails, the reason no longer holds: public.daily_job_runs: the app role gained INSERT"},
		{"licenses become readable", `GRANT SELECT ON public.licenses TO draqen_app`, "public.licenses: the app role gained a privilege"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { t.Parallel(); mustContain(t, staticMutated(t, c.sql), c.want) })
	}
}

func TestExpiredApprovalFailsTheRun(t *testing.T) {
	a := approvals["exempt:public.plans"]
	approvals["exempt:public.plans"] = approval{a.owner, "2020-01-01", a.cols, a.removal}
	defer func() { approvals["exempt:public.plans"] = a }()
	_, e := newEnv(t, testkit.Options{})
	mustContain(t, listed(t, e), "exempt entry public.plans needs a live approval")
}
