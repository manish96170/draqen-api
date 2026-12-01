//go:build dbtest

package scheduler_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/scheduler"
)

// B03: the activation gate reads the catalog as the system role and refuses every mutation of the restricted contract; the restore
// statement puts it back so each mutation is judged alone.
func TestActivationGateRefusesWeakContracts(t *testing.T) {
	admin, sys := startPG(t)
	d := openDB(t, sys)
	ctx := context.Background()
	if err := scheduler.Verify(ctx, d, true); err != nil {
		t.Fatalf("baseline: %v", err)
	}
	nil0 := `'00000000-0000-0000-0000-000000000000'::uuid`
	for _, m := range []struct{ name, mut, undo string }{
		{"rls disabled on jobs", `ALTER TABLE jobs DISABLE ROW LEVEL SECURITY`, `ALTER TABLE jobs ENABLE ROW LEVEL SECURITY`},
		{"rls not forced on ledger", `ALTER TABLE daily_job_runs NO FORCE ROW LEVEL SECURITY`, `ALTER TABLE daily_job_runs FORCE ROW LEVEL SECURITY`},
		{"broad ledger policy", `DROP POLICY system_runs ON daily_job_runs; CREATE POLICY system_runs ON daily_job_runs TO draqen_system USING (true) WITH CHECK (true)`,
			`DROP POLICY system_runs ON daily_job_runs; CREATE POLICY system_runs ON daily_job_runs TO draqen_system USING (workspace_id = ` + nil0 + `) WITH CHECK (workspace_id = ` + nil0 + `)`},
		{"no ledger policy", `DROP POLICY system_runs ON daily_job_runs`,
			`CREATE POLICY system_runs ON daily_job_runs TO draqen_system USING (workspace_id = ` + nil0 + `) WITH CHECK (workspace_id = ` + nil0 + `)`},
		{"no jobs read policy", `DROP POLICY system_claim_read ON jobs`, `CREATE POLICY system_claim_read ON jobs FOR SELECT TO draqen_system USING (true)`},
		{"no jobs write policy", `DROP POLICY system_claim_write ON jobs`, `CREATE POLICY system_claim_write ON jobs FOR UPDATE TO draqen_system USING (true) WITH CHECK (true)`},
		{"ledger delete grant", `GRANT DELETE ON daily_job_runs TO draqen_system`, `REVOKE DELETE ON daily_job_runs FROM draqen_system`},
		{"missing ledger insert", `REVOKE INSERT ON daily_job_runs FROM draqen_system`, `GRANT INSERT ON daily_job_runs TO draqen_system`},
		{"missing jobs column", `REVOKE SELECT (created_at) ON jobs FROM draqen_system`, `GRANT SELECT (created_at) ON jobs TO draqen_system`},
		{"payload readable", `GRANT SELECT (payload) ON jobs TO draqen_system`, `REVOKE SELECT (payload) ON jobs FROM draqen_system`},
		{"payload writable", `GRANT UPDATE (payload) ON jobs TO draqen_system`, `REVOKE UPDATE (payload) ON jobs FROM draqen_system`},
		{"workspace_id writable", `GRANT UPDATE (workspace_id) ON jobs TO draqen_system`, `REVOKE UPDATE (workspace_id) ON jobs FROM draqen_system`},
		{"jobs delete grant", `GRANT DELETE ON jobs TO draqen_system`, `REVOKE DELETE ON jobs FROM draqen_system`},
		{"no dispatched_at update", `REVOKE UPDATE (dispatched_at) ON jobs FROM draqen_system`, `GRANT UPDATE (dispatched_at) ON jobs TO draqen_system`},
		{"or true ledger policy", `DROP POLICY system_runs ON daily_job_runs; CREATE POLICY system_runs ON daily_job_runs TO draqen_system USING (workspace_id = ` + nil0 + ` OR true) WITH CHECK (workspace_id = ` + nil0 + ` OR true)`,
			`DROP POLICY system_runs ON daily_job_runs; CREATE POLICY system_runs ON daily_job_runs TO draqen_system USING (workspace_id = ` + nil0 + `) WITH CHECK (workspace_id = ` + nil0 + `)`},
		{"broad check only", `DROP POLICY system_runs ON daily_job_runs; CREATE POLICY system_runs ON daily_job_runs TO draqen_system USING (workspace_id = ` + nil0 + `) WITH CHECK (true)`,
			`DROP POLICY system_runs ON daily_job_runs; CREATE POLICY system_runs ON daily_job_runs TO draqen_system USING (workspace_id = ` + nil0 + `) WITH CHECK (workspace_id = ` + nil0 + `)`},
		{"public ledger policy", `CREATE POLICY wide ON daily_job_runs USING (true)`, `DROP POLICY wide ON daily_job_runs`},
		{"inherited role policy", `CREATE ROLE grp NOLOGIN; GRANT grp TO draqen_system WITH INHERIT TRUE; CREATE POLICY wide ON daily_job_runs TO grp USING (true) WITH CHECK (true)`, `DROP POLICY wide ON daily_job_runs; REVOKE grp FROM draqen_system; DROP ROLE grp`},
		{"broadened ws_isolation under its own name", `DROP POLICY ws_isolation ON daily_job_runs; CREATE POLICY ws_isolation ON daily_job_runs USING (true)`,
			`DROP POLICY ws_isolation ON daily_job_runs; CREATE POLICY ws_isolation ON daily_job_runs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)`},
		{"wide jobs policy beside system", `DROP POLICY ws_isolation ON jobs; CREATE POLICY ws_isolation ON jobs USING (workspace_id IS NOT NULL OR true)`,
			`DROP POLICY ws_isolation ON jobs; CREATE POLICY ws_isolation ON jobs USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)`},
		{"restrictive ledger policy dropped", `DROP POLICY system_nil_only ON daily_job_runs`,
			`CREATE POLICY system_nil_only ON daily_job_runs AS RESTRICTIVE FOR ALL TO draqen_system USING (workspace_id = ` + nil0 + `) WITH CHECK (workspace_id = ` + nil0 + `)`},
		{"restrictive jobs insert policy dropped", `DROP POLICY system_insert_nil_only ON jobs`,
			`CREATE POLICY system_insert_nil_only ON jobs AS RESTRICTIVE FOR INSERT TO draqen_system WITH CHECK (workspace_id IS NULL)`},
		{"ledger key columns writable", `GRANT UPDATE (job, day) ON daily_job_runs TO draqen_system`, `REVOKE UPDATE (job, day) ON daily_job_runs FROM draqen_system`},
		{"last_error readable", `GRANT SELECT (last_error) ON jobs TO draqen_system`, `REVOKE SELECT (last_error) ON jobs FROM draqen_system`},
		{"restrictive policy on a non-inherited group", `CREATE ROLE grp2 NOLOGIN; GRANT grp2 TO draqen_system WITH INHERIT FALSE, SET FALSE; DROP POLICY system_nil_only ON daily_job_runs; CREATE POLICY system_nil_only ON daily_job_runs AS RESTRICTIVE FOR ALL TO grp2 USING (workspace_id = ` + nil0 + `) WITH CHECK (workspace_id = ` + nil0 + `)`,
			`DROP POLICY system_nil_only ON daily_job_runs; CREATE POLICY system_nil_only ON daily_job_runs AS RESTRICTIVE FOR ALL TO draqen_system USING (workspace_id = ` + nil0 + `) WITH CHECK (workspace_id = ` + nil0 + `); REVOKE grp2 FROM draqen_system; DROP ROLE grp2`},
		{"bypassrls", `ALTER ROLE draqen_system BYPASSRLS`, `ALTER ROLE draqen_system NOBYPASSRLS`},
	} {
		if _, err := admin.Exec(ctx, m.mut); err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
		if err := scheduler.Verify(ctx, d, true); !errors.Is(err, scheduler.ErrNotActivated) {
			t.Errorf("%s: gate accepted it (%v)", m.name, err)
		}
		if _, err := admin.Exec(ctx, m.undo); err != nil {
			t.Fatalf("%s undo: %v", m.name, err)
		}
	}
	if err := scheduler.Verify(ctx, d, true); err != nil {
		t.Fatalf("restored: %v", err)
	}
}

// Run and Handle refuse to lead anything while the gate fails: the tick never runs.
func TestRunAndHandleFailClosedWhenRLSDisabled(t *testing.T) {
	admin, sys := startPG(t)
	var n int
	tk := scheduler.Tick{Name: "tick-t", Cadence: time.Minute, Run: func(context.Context, time.Time) error { n++; return nil }}
	s := sched(t, openDB(t, sys), tk)
	if _, err := admin.Exec(context.Background(), `ALTER TABLE daily_job_runs DISABLE ROW LEVEL SECURITY`); err != nil {
		t.Fatal(err)
	}
	if err := s.Handle(context.Background(), "tick-t", time.Now()); !errors.Is(err, scheduler.ErrNotActivated) || n != 0 {
		t.Fatalf("handle: %v n=%d", err, n)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Run(ctx); !errors.Is(err, scheduler.ErrNotActivated) || n != 0 {
		t.Fatalf("run: %v n=%d", err, n)
	}
}

// M04: a permanently failing oldest job does not stop the batch, and a tenant with a large backlog does not starve a small one.
func TestPoisonJobAndTenantFairness(t *testing.T) {
	admin, sys := startPG(t)
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	ins := `INSERT INTO jobs (id, workspace_id, queue, kind, created_at) SELECT gen_random_uuid(), $1, 'jobs-bulk', 'system.daily', now() - interval '1 hour' + (g * interval '1 second') FROM generate_series(1, $2) g`
	for ws, n := range map[uuid.UUID]int{a: 2000, b: 5} {
		if _, err := admin.Exec(ctx, ins, ws, n); err != nil {
			t.Fatal(err)
		}
	}
	var poison uuid.UUID
	if err := admin.QueryRow(ctx, `SELECT id FROM jobs WHERE workspace_id = $1 ORDER BY created_at LIMIT 1`, a).Scan(&poison); err != nil {
		t.Fatal(err)
	}
	bSent := 0
	err := scheduler.Republish(ctx, openDB(t, sys), func(_ context.Context, j scheduler.PendingJob) error {
		if j.ID == poison {
			return errors.New("injected")
		}
		if j.Workspace == b {
			bSent++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var left int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE dispatched_at IS NULL`).Scan(&left); err != nil || left != 1 || bSent != 5 {
		t.Fatalf("undispatched=%d (want only the poison row) bSent=%d err=%v", left, bSent, err)
	}
}

// The gate compares decompiled policy text: a role-level quote_all_identifiers must not make valid policies look wrong.
func TestGateIsIndependentOfQuoteAllIdentifiers(t *testing.T) {
	admin, sys := startPG(t)
	if _, err := admin.Exec(context.Background(), `ALTER ROLE draqen_system SET quote_all_identifiers = on`); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.Verify(context.Background(), openDB(t, sys), true); err != nil {
		t.Fatalf("valid contract refused under quote_all_identifiers=on: %v", err)
	}
}
