//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
	"time"
)

const claimCall = `SELECT r_outcome, r_token, r_payload::text FROM ops.claim_job_by_id('00000000-0000-0000-0000-0000000000c1', 'w', $1, $2)`

// F00-U120: the system role claims one job by id through the definer function and gets its payload only as the claimant; it still cannot SELECT the
// column, and no other runtime role can execute the function. Each policy and grant the function needs is load-bearing: without it the claim fails closed.
func TestClaimJobByIDRolesAndGrants(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	su, sys := e.conn(t, "postgres", "draqen"), e.conn(t, "draqen_system", "draqen")
	if _, err := su.Exec(ctx, `INSERT INTO job_kinds (key, queue, owner_domain, timeout_s, description) VALUES ('t.byid', 'jobs-bulk', '06', 60, 't') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(ctx, `INSERT INTO jobs (id, workspace_id, queue, kind, payload, run_at) VALUES ('00000000-0000-0000-0000-0000000000c1', $1, 'jobs-bulk', 't.byid', '{"tenant":"A"}', now() - interval '1 minute')`, wsA); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"draqen_app", "draqen_worker", "draqen_authn", "draqen_public", "draqen_reporting"} {
		now := time.Now().UTC()
		if _, err := e.conn(t, role, "draqen").Exec(ctx, claimCall, now, now.Add(time.Minute)); sqlState(err) != "42501" {
			t.Errorf("%s executes ops.claim_job_by_id: %v", role, err)
		}
	}
	now := time.Now().UTC()
	var out string
	var token, payload *string
	if err := sys.QueryRow(ctx, claimCall, now, now.Add(time.Minute)).Scan(&out, &token, &payload); err != nil || out != "claimed" || token == nil || payload == nil || !strings.Contains(*payload, "tenant") {
		t.Fatalf("claim: %v %v %v %v", out, token, payload, err)
	}
	for _, q := range []string{`SELECT payload FROM jobs`, `SELECT * FROM jobs`, `UPDATE jobs SET payload = '{}'`} {
		if _, err := sys.Exec(ctx, q); sqlState(err) != "42501" {
			t.Errorf("after a claim the system role ran %q: %v", q, err)
		}
	}
	if err := sys.QueryRow(ctx, claimCall, now, now.Add(time.Minute)).Scan(&out, &token, &payload); err != nil || out != "leased" || token != nil || payload != nil {
		t.Fatalf("a second claim: %v %v %v %v", out, token, payload, err)
	}
	if _, err := su.Exec(ctx, `UPDATE jobs SET state = 'queued', locked_by = NULL, locked_until = NULL WHERE id = '00000000-0000-0000-0000-0000000000c1'`); err != nil {
		t.Fatal(err)
	}
	for _, m := range [][2]string{
		{`DROP POLICY definer_claim_by_id_write ON jobs`, `CREATE POLICY definer_claim_by_id_write ON jobs FOR UPDATE TO draqen_definer USING (state IN ('queued', 'running')) WITH CHECK (state = 'running')`},
		{`REVOKE UPDATE (locked_by) ON jobs FROM draqen_definer`, `GRANT UPDATE (locked_by) ON jobs TO draqen_definer`},
	} {
		if _, err := su.Exec(ctx, m[0]); err != nil {
			t.Fatal(err)
		}
		err := sys.QueryRow(ctx, claimCall, now, now.Add(time.Minute)).Scan(&out, &token, &payload)
		if _, e2 := su.Exec(ctx, m[1]); e2 != nil {
			t.Fatal(e2)
		}
		var state string
		if e3 := su.QueryRow(ctx, `SELECT state FROM jobs WHERE id = '00000000-0000-0000-0000-0000000000c1'`).Scan(&state); e3 != nil || state != "queued" || out == "claimed" || (err != nil && sqlState(err) != "42501") {
			t.Errorf("%s: the claim must fail closed (refused or busy, the row untouched), got %q %v, row %q", m[0], out, err, state)
		}
	}
	if _, err := su.Exec(ctx, `DROP POLICY definer_claim_by_id_read ON jobs`); err != nil {
		t.Fatal(err)
	}
	if err := sys.QueryRow(ctx, claimCall, now, now.Add(time.Minute)).Scan(&out, &token, &payload); err != nil || out == "claimed" || payload != nil {
		t.Errorf("without the read policy the function must not claim: %q %v", out, err)
	}
}
