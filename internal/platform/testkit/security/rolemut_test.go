//go:build dbtest

package security

import "testing"

// TestRolePoliciesAreReviewedByRole: a policy TO draqen_system or draqen_definer is not tested against the app predicate, but each one is
// pinned by expression; a new, widened or vanished one fails the run, and so does a weakening of the policy the app role is subject to.
func TestRolePoliciesAreReviewedByRole(t *testing.T) {
	cases := []struct{ name, sql, want string }{
		{"new system policy", `CREATE POLICY rogue ON public.consumer_inbox FOR SELECT TO draqen_system USING (true)`, "public.consumer_inbox|rogue: policy TO draqen_system is not pinned"},
		{"pinned system policy widened", `ALTER POLICY system_inbox_read ON public.consumer_inbox USING (true)`, "public.consumer_inbox|system_inbox_read: policy differs from its pin"},
		{"pinned restrictive policy loosened", `ALTER POLICY system_nil_only ON public.daily_job_runs USING (true) WITH CHECK (true)`, "public.daily_job_runs|system_nil_only: policy differs from its pin"},
		{"pinned definer policy widened", `ALTER POLICY definer_instance_envelope ON public.outbox USING (true)`, "public.outbox|definer_instance_envelope: policy differs from its pin"},
		{"pinned policy dropped", `DROP POLICY system_seal_read ON public.audit_log`, "public.audit_log|system_seal_read: pinned policy is gone"},
		{"restrictive pin dropped", `DROP POLICY system_insert_nil_only ON public.jobs`, "public.jobs|system_insert_nil_only: pinned policy is gone"},
		{"ws_isolation dropped", `DROP POLICY ws_isolation ON public.usage_counters`, "public.usage_counters: tenant table has no permissive policy applying to the app role"},
		{"ws_isolation weakened", `ALTER POLICY ws_isolation ON public.api_usage_hourly USING (true)`, "public.api_usage_hourly: policy USING does not test app.workspace_id"},
		{"FORCE removed on a definer-seeded table", `ALTER TABLE public.consumer_inbox NO FORCE ROW LEVEL SECURITY`, "public.consumer_inbox: FORCE ROW LEVEL SECURITY is missing"},
		{"policy for the app role on a system table", `CREATE POLICY leak ON public.daily_job_runs TO draqen_app USING (true)`, "public.daily_job_runs: policy USING does not test app.workspace_id"},
		{"partition gets a policy of its own", `CREATE POLICY own ON public.outbox_default TO draqen_system USING (true)`, "public.outbox_default: partition has a policy of its own"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { t.Parallel(); mustContain(t, staticMutated(t, c.sql), c.want) })
	}
}

// TestDefinerAndViewInventoryIsPinned: an uninventoried definer function, a changed EXECUTE set and a view that is not a barrier owned by the
// constrained definer each fail the run (the inventory of tests/roles, checked from the app role's side).
func TestDefinerAndViewInventoryIsPinned(t *testing.T) {
	cases := []struct{ name, sql, want string }{
		{"new definer function", `CREATE FUNCTION ops.rogue() RETURNS int LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS 'SELECT 1'`, "ops.rogue(): SECURITY DEFINER function is not in definerAllow"},
		{"execute widened", `SET ROLE draqen_definer; GRANT EXECUTE ON FUNCTION ops.system_job_payload(uuid, text) TO draqen_app; RESET ROLE`, "removal test of definerAllow:ops.system_job_payload(uuid,text) fails"},
		{"search path changed", `SET ROLE draqen_definer; ALTER FUNCTION audit.write(text, text, text, text, uuid, jsonb) SET search_path = public; RESET ROLE`, "removal test of definerAllow:audit.write"},
		{"view loses security barrier", `SET ROLE draqen_definer; ALTER VIEW public.feature_flags_effective SET (security_barrier = false); RESET ROLE`, "removal test of viewAllow:public.feature_flags_effective fails"},
		{"new definer-rights view", `CREATE VIEW public.rogue_view AS SELECT key FROM public.plans; GRANT SELECT ON public.rogue_view TO PUBLIC`, "public.rogue_view: relation of kind v runs with its owner's rights and is not in viewAllow"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { t.Parallel(); mustContain(t, staticMutated(t, c.sql), c.want) })
	}
}

// TestBehaviouralRoleMutations: the cases that only the probes can report (a leaking policy on an owner-seeded table, a seed that is refused)
// run the whole suite.
func TestBehaviouralRoleMutations(t *testing.T) {
	cases := []struct{ name, sql, want string }{
		{"owner-seeded table made readable with a leaking policy", `GRANT SELECT ON public.feature_flags TO draqen_app; DROP POLICY ws_isolation ON public.feature_flags; ` +
			`CREATE POLICY ws_isolation ON public.feature_flags USING (true) WITH CHECK (` + using + `)`, "public.feature_flags: tenant B reads"},
		{"owner-seeded seed rejected unexpectedly", `ALTER TABLE public.workspace_plans ADD CONSTRAINT never CHECK (seats IS NULL AND false)`, "public.workspace_plans: cannot seed statement 0"},
		{"app-seeded seed rejected unexpectedly", `ALTER TABLE public.usage_counters ADD CONSTRAINT never CHECK (value < 0)`, "public.usage_counters: cannot seed statement 0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { t.Parallel(); mustReport(t, mutated(t, c.sql), c.want) })
	}
}

func TestSeedingNothingFailsTheRun(t *testing.T) {
	mustReport(t, mutated(t, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`), "a vacuous run fails")
}
