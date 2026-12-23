//go:build dbtest

package customers_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/customers"
)

// Budget (F14 11.5): summary of a 50k-issue customer p95 < 200 ms. 50,000 issues of one customer (every tenth linked to a request) are seeded; the bound is
// the budget itself over 15 timed runs through the real service, authorizer and composer (the plan is the server's choice on the real issue indexes).
func TestSummaryOf50kIssuesUnderTheBudget(t *testing.T) {
	r := newRig(t, "big50", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Big"})
	seedIssues(t, r, c.ID().String())
	r.owner(t, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, customer_id, created_at)
SELECT md5(':WS:big' || g)::uuid, ':WS:', md5(':WS:t')::uuid, 1000 + g, md5(':WS:it')::uuid, 'b' || g, md5(':WS:st-started')::uuid, 'started', 'z' || g, '`+c.ID().String()+`', now() - (g % 40 || ' days')::interval
FROM generate_series(1, 50000) g;
INSERT INTO customer_requests (id, workspace_id, customer_id, body_json, body_text) VALUES (md5(':WS:bigrq')::uuid, ':WS:', '`+c.ID().String()+`', '{}', 'b');
INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) SELECT ':WS:', md5(':WS:bigrq')::uuid, md5(':WS:big' || g)::uuid, '`+c.ID().String()+`' FROM generate_series(1, 50000, 10) g;
ANALYZE issues; ANALYZE customer_request_issues`)
	a := r.actor("adminiss")
	if _, err := r.svc.Summary(r.ctx, a, c.Slug()); err != nil {
		t.Fatal(err)
	}
	var took []time.Duration
	for i := 0; i < 15; i++ {
		start := time.Now()
		s, err := r.svc.Summary(r.ctx, a, c.Slug())
		if err != nil || s.OpenIssueCount < 50000 {
			t.Fatal(err, s)
		}
		took = append(took, time.Since(start))
	}
	slices.Sort(took)
	t.Logf("summary of 50k issues: p50 %v max %v", took[7], took[14])
	// The package runs under -race (about 4x slower than production) on a shared CI host: the hard bound here is 1 s; the 200 ms budget is asserted on the
	// server execution time of the statement by TestSummaryStatementUnderTheBudget (no race detector, no client).
	if p95 := took[14*95/100]; p95 > time.Second {
		t.Errorf("p95 %v over the 1 s bound", p95)
	}
}

// The statement of the summary on 50,000 issues of one customer: the server's own execution time (EXPLAIN ANALYZE) is under the 200 ms p95 budget, and the
// waiting-on-customer pauses are read once (a hashed subplan), not once per issue.
func TestSummaryStatementUnderTheBudget(t *testing.T) {
	r := newRig(t, "big50b", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Big"})
	seedIssues(t, r, c.ID().String())
	r.owner(t, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, customer_id, created_at)
SELECT md5(':WS:big' || g)::uuid, ':WS:', md5(':WS:t')::uuid, 1000 + g, md5(':WS:it')::uuid, 'b' || g, md5(':WS:st-started')::uuid, 'started', 'z' || g, '`+c.ID().String()+`', now() - (g % 40 || ' days')::interval
FROM generate_series(1, 50000) g; ANALYZE issues`)
	plan, ms := customers.ExplainSummary(t, r.ownerConn(t), r.ws, c.ID())
	if strings.Contains(plan, "SubPlan 1") && strings.Contains(plan, "loops=50") {
		t.Errorf("per-issue subplan:\n%s", plan)
	}
	if ms > 200 {
		t.Errorf("execution %.1f ms over the 200 ms budget:\n%s", ms, plan)
	}
	t.Logf("summary statement on 50k issues: %.1f ms", ms)
}
