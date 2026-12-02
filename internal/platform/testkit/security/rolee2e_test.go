//go:build dbtest

package security

import (
	"context"
	"reflect"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// policiesOf is every policy of every relation, by relation: what a restore must give back exactly.
func policiesOf(t *testing.T, e env) map[string][]policy {
	t.Helper()
	tabs, err := loadCatalog(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string][]policy{}
	for _, tb := range tabs {
		m[tb.full()] = tb.Policies
	}
	return m
}

// TestRolePolicyClassesEndToEnd: one representative mutation per policy class runs the WHOLE suite (runSuite, so the proof includes that
// runSuite calls the policy checks) and must turn it red; the same mutation followed by its restore must leave the catalogue exactly as it
// was and the whole suite green. The clone of the red run holds fixture rows, so the green run uses a second clone that was mutated and
// restored before any suite ran.
func TestRolePolicyClassesEndToEnd(t *testing.T) {
	cases := []struct{ name, mutate, restore, want string }{
		{"app ws_isolation missing", `DROP POLICY ws_isolation ON public.usage_counters`, pol("ws_isolation", "public.usage_counters"),
			"public.usage_counters: tenant table has no permissive policy applying to the app role"},
		{"app ws_isolation wide", `ALTER POLICY ws_isolation ON public.api_usage_hourly USING (true)`,
			`ALTER POLICY ws_isolation ON public.api_usage_hourly USING (` + using + `)`, "public.api_usage_hourly: policy USING does not test app.workspace_id"},
		{"system pin widened", `ALTER POLICY system_inbox_read ON public.consumer_inbox USING (true)`,
			`ALTER POLICY system_inbox_read ON public.consumer_inbox USING (workspace_id IS NULL)`, "public.consumer_inbox|system_inbox_read: policy differs from its pin"},
		{"definer pin dropped", `DROP POLICY instance_defaults ON public.feature_flags`,
			`CREATE POLICY instance_defaults ON public.feature_flags FOR SELECT TO draqen_definer USING (workspace_id IS NULL)`, "public.feature_flags|instance_defaults: pinned policy is gone"},
		{"system pin dropped", `DROP POLICY system_seal_read ON public.audit_log`,
			`CREATE POLICY system_seal_read ON public.audit_log FOR SELECT TO draqen_system USING (true)`, "public.audit_log|system_seal_read: pinned policy is gone"},
		{"restrictive pin dropped", `DROP POLICY system_insert_nil_only ON public.jobs`,
			`CREATE POLICY system_insert_nil_only ON public.jobs AS RESTRICTIVE FOR INSERT TO draqen_system WITH CHECK (workspace_id IS NULL)`, "public.jobs|system_insert_nil_only: pinned policy is gone"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			mustReport(t, mutated(t, c.mutate), c.want)

			_, e := newEnv(t, testkit.Options{})
			before := policiesOf(t, e)
			if err := e.owner(c.mutate); err != nil {
				t.Fatal(err)
			}
			if reflect.DeepEqual(before, policiesOf(t, e)) {
				t.Fatal("the mutation changed no policy")
			}
			if err := e.owner(c.restore); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, policiesOf(t, e)) {
				t.Fatal("the restore does not give back the original policy definitions")
			}
			if r := runSuite(context.Background(), e); len(r.fails) > 0 {
				t.Fatalf("the suite is not green after the restore: %v", r.fails)
			}
		})
	}
}
