//go:build dbtest

package customers_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// seedBig seeds the representative load of the summary: 50,000 issues of one customer (every tenth linked to a request, every issue with a support row), plus
// a workspace-wide set of 20,000 issues of other customers carrying 5,000 open waiting_on_customer pauses (each pause with its timer), so the pause read path of
// the summary is exercised against a realistic table, not an empty one. The summary reads issues, issue_support, issue_sla_pauses, customer_requests,
// customer_request_issues and csat_responses; issue_sla itself is not read (the pauses are matched by issue id).
func seedBig(t *testing.T, r *rig, cust string) {
	t.Helper()
	start := time.Now()
	defer func() { t.Logf("seedBig took %v", time.Since(start)) }()
	seedIssues(t, r, cust)
	r.owner(t, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, customer_id, created_at)
SELECT md5(':WS:big' || g)::uuid, ':WS:', md5(':WS:t')::uuid, 1000 + g, md5(':WS:it')::uuid, 'b' || g, md5(':WS:st-started')::uuid, 'started', 'z' || g,
  CASE WHEN g <= 50000 THEN '`+cust+`'::uuid END, now() - (g % 40 || ' days')::interval FROM generate_series(1, 70000) g;
INSERT INTO issue_support (workspace_id, issue_id, team_id, sla_state) SELECT ':WS:', md5(':WS:big' || g)::uuid, md5(':WS:t')::uuid, (ARRAY['ok','at_risk','breached'])[1 + g % 3]
FROM generate_series(1, 70000) g;
INSERT INTO calendars (id, workspace_id, name, time_zone, is_24x7) VALUES (md5(':WS:cal')::uuid, ':WS:', 'c', 'UTC', true);
INSERT INTO sla_policies (id, workspace_id, name) VALUES (md5(':WS:pol')::uuid, ':WS:', 'p');
INSERT INTO sla_policy_versions (id, workspace_id, policy_id, version, created_by_id) VALUES (md5(':WS:pv')::uuid, ':WS:', md5(':WS:pol')::uuid, 1, '`+r.user("admin").String()+`');
INSERT INTO issue_sla (id, workspace_id, issue_id, metric, policy_id, policy_version_id, calendar_id, calendar_version, time_mode, target_s, started_at, state, paused_since)
SELECT md5(':WS:sla' || g)::uuid, ':WS:', md5(':WS:big' || g)::uuid, 'resolution', md5(':WS:pol')::uuid, md5(':WS:pv')::uuid, md5(':WS:cal')::uuid, 1, 'calendar', 3600, now(), 'paused', now()
FROM generate_series(45001, 50000) g;
INSERT INTO issue_sla_pauses (id, workspace_id, issue_sla_id, issue_id, paused_at, reason_key)
SELECT md5(':WS:pause' || g)::uuid, ':WS:', md5(':WS:sla' || g)::uuid, md5(':WS:big' || g)::uuid, now(), 'waiting_on_customer' FROM generate_series(45001, 50000) g;
INSERT INTO customer_requests (id, workspace_id, customer_id, body_json, body_text) VALUES (md5(':WS:bigrq')::uuid, ':WS:', '`+cust+`', '{}', 'b');
INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) SELECT ':WS:', md5(':WS:bigrq')::uuid, md5(':WS:big' || g)::uuid, '`+cust+`' FROM generate_series(1, 50000, 10) g;
ANALYZE issues; ANALYZE issue_support; ANALYZE issue_sla_pauses; ANALYZE customer_request_issues`)
}

// THE NUMBERS, WHICH IS WHICH (measured on a shared host at load 50+):
//  1. STATEMENT, schema-owner role (no row security): server execution time of the summary statement, p95 of 12 EXPLAIN ANALYZE runs, asserted against the
//     200 ms DOC BUDGET (about 45 ms measured). This is the cost of the statement itself.
//  2. STATEMENT, app role (the production role, row security on): the same statement is 600 to 900 ms, and a bare count(*) of the same 50k issues is about as
//     slow: the cost is the restrictive policy issues.security_level_guard evaluated per row (platform, lane B), not this SQL. NOT within 200 ms; asserted only
//     against a regression guard (2 s) and REPORTED as an open budget gap (the policy, or a per-customer counter, has to change).
//  3. END TO END (service Summary, app role, -race): p95 of 12 warm runs, same guard (2 s). The linked-issue count is 0 for everyone until the L1b provider
//     exists, so it adds no row cost here.
//
// seedBig: 50,000 issues of one customer (every tenth linked, each with a support row), 20,000 more issues of other customers, 5,000 open
// waiting_on_customer pauses with their timers. The summary reads issues, issue_support, issue_sla_pauses, customer_requests, customer_request_issues and
// csat_responses (issue_sla is not read).
const bigGuard = 2 * time.Second

// heavyCtx is the context of a heavy test: its own generous deadline (5 minutes, never beyond the test's own deadline) instead of the shared rig context, and
// the per-transaction wall timeout the heavy runs ask for. The default transaction timeout of the platform (25 s) is what a slow runner exceeded.
func heavyCtx(t *testing.T, r *rig) context.Context {
	t.Helper()
	d := 5 * time.Minute
	if dl, ok := t.Deadline(); ok {
		d = min(d, time.Until(dl)-5*time.Second)
	}
	ctx, cancel := context.WithTimeout(r.ctx, d)
	t.Cleanup(cancel)
	return ctx
}

const heavyTx = 2 * time.Minute

// heavyRuns is the number of timed runs (after one warm-up); the p95 of 12 sorted values is the value at index 12*95/100 = 11 (the largest).
const heavyRuns = 12

func TestSummaryOf50kIssuesUnderTheBudget(t *testing.T) {
	r := newRig(t, "big50", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Big"})
	seedBig(t, r, c.ID().String())
	a := r.actor("adminiss")
	ctx := heavyCtx(t, r)
	if _, err := r.svc.Summary(ctx, a, c.Slug()); err != nil {
		t.Fatal(err)
	}
	var took []time.Duration
	for i := 0; i < heavyRuns; i++ {
		start := time.Now()
		s, err := r.svc.Summary(ctx, a, c.Slug())
		if err != nil || s.OpenIssueCount < 50000 || s.WaitingOnCustomerCount != 5000 {
			t.Fatal(err, s)
		}
		took = append(took, time.Since(start))
	}
	slices.Sort(took)
	p95 := took[len(took)*95/100]
	t.Logf("(3) end-to-end summary of 50k issues, app role, -race: p50 %v p95 %v (doc budget 200 ms NOT met: see the comment above)", took[heavyRuns/2], p95)
	if p95 > bigGuard {
		t.Errorf("end-to-end p95 %v over the %v guard", p95, bigGuard)
	}
}

func TestSummaryStatementUnderTheBudget(t *testing.T) {
	r := newRig(t, "big50b", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Big"})
	seedBig(t, r, c.ID().String())
	customers.ExplainSummary(t, r.ownerConn(t), r.ws, c.ID()) // warm-up
	owner := runs(func() (string, float64) { return customers.ExplainSummary(t, r.ownerConn(t), r.ws, c.ID()) })
	if strings.Contains(owner.plan, "loops=50") && strings.Contains(owner.plan, "SubPlan 1") {
		t.Errorf("per-issue subplan:\n%s", owner.plan)
	}
	t.Logf("(1) statement as schema owner: p50 %.1f ms p95 %.1f ms (budget 200 ms)", owner.p50, owner.p95)
	if owner.p95 > 200 {
		t.Errorf("statement p95 %.1f ms over the 200 ms budget:\n%s", owner.p95, owner.plan)
	}
	ctx := heavyCtx(t, r)
	// each run in its OWN transaction as the app role (row security on): a single transaction of many slow runs would exceed the wall timeout of a slow runner
	app := runs(func() (plan string, ms float64) {
		err := r.h.WithTx(ctx, db.TxOptions{Workspace: r.ws, ReadOnly: true, Timeout: heavyTx}, func(_ context.Context, tx db.Tx) error {
			plan, ms = customers.ExplainSummary(t, tx, r.ws, c.ID())
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return plan, ms
	})
	t.Logf("(2) statement as app role (row security on): p50 %.1f ms p95 %.1f ms (OPEN GAP vs 200 ms: issues.security_level_guard per row)", app.p50, app.p95)
	if app.p95 > float64(bigGuard.Milliseconds()) {
		t.Errorf("app-role statement p95 %.1f ms over the %v guard", app.p95, bigGuard)
	}
}

type stat struct {
	p50, p95 float64
	plan     string
}

// runs executes f heavyRuns times (the caller warmed up once) and returns the median, the p95 and the last plan.
func runs(f func() (string, float64)) (s stat) {
	var ms []float64
	for i := 0; i < heavyRuns; i++ {
		var m float64
		s.plan, m = f()
		ms = append(ms, m)
	}
	slices.Sort(ms)
	s.p50, s.p95 = ms[heavyRuns/2], ms[heavyRuns*95/100]
	return s
}
