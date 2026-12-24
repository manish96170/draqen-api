//go:build dbtest

package customers_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// counterSnap is the whole state of the customer rows that a counters run must keep, as text.
func (r *rig) counterSnap(t *testing.T) string {
	t.Helper()
	return r.ownerStr(t, `SELECT string_agg(name || ':' || open_issue_count || ':' || breached_open_count || ':v' || version, ',' ORDER BY name) FROM customers WHERE workspace_id = $1`, r.ws)
}

func (r *rig) pair(t *testing.T, id uuid.UUID) string {
	t.Helper()
	return r.ownerStr(t, `SELECT open_issue_count || '/' || breached_open_count FROM customers WHERE id = $1`, id)
}

func (r *rig) refresh(t *testing.T, id uuid.UUID) customers.RefreshResult {
	t.Helper()
	res, err := customers.RefreshCustomer(bg, r.h, r.ws, id)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (r *rig) addIssue(t *testing.T, n int, cust, cat, extra, sla string) {
	t.Helper()
	cols, vals := "", ""
	if extra != "" {
		p := strings.SplitN(extra, "=", 2)
		cols, vals = ", "+p[0], ", "+p[1]
	}
	r.owner(t, fmt.Sprintf(`INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, customer_id%s)
VALUES (md5(':WS:ci%d')::uuid, ':WS:', md5(':WS:t')::uuid, %d, md5(':WS:it')::uuid, 'i', md5(':WS:st-%s')::uuid, '%s', 'k%d', %s%s)`, cols, n, 5000+n, cat, cat, n, cust, vals))
	if sla != "" {
		r.owner(t, fmt.Sprintf(`INSERT INTO issue_support (workspace_id, issue_id, team_id, sla_state) VALUES (':WS:', md5(':WS:ci%d')::uuid, md5(':WS:t')::uuid, '%s')`, n, sla))
	}
}

func counterRig(t *testing.T, tag string) (*rig, uuid.UUID) {
	t.Helper()
	r := newRig(t, tag, u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	seedIssues(t, r, c.ID().String()) // schema; the five seed issues are detached from every customer
	r.owner(t, `UPDATE issues SET customer_id = NULL`)
	return r, c.ID()
}

func q(id uuid.UUID) string { return "'" + id.String() + "'" }

func TestCounterMatrix(t *testing.T) {
	r, c := counterRig(t, "cmat")
	other := r.create(t, "admin", customers.CreateInput{Name: "Other"}).ID()
	empty := r.create(t, "admin", customers.CreateInput{Name: "Empty"}).ID()
	r.addIssue(t, 1, q(c), "started", "", "breached")
	r.addIssue(t, 2, q(c), "unstarted", "", "ok")
	r.addIssue(t, 3, q(c), "completed", "", "breached")
	r.addIssue(t, 4, q(c), "canceled", "", "breached")
	r.addIssue(t, 5, q(c), "started", "deleted_at=now()", "breached")
	r.addIssue(t, 6, q(c), "started", "archived_at=now()", "breached")
	r.addIssue(t, 7, q(c), "started", "", "")
	r.addIssue(t, 8, q(c), "unstarted", "merged_into_issue_id=md5(':WS:ci1')::uuid", "breached")
	r.addIssue(t, 9, q(other), "started", "", "breached")
	for _, id := range []uuid.UUID{c, other, empty} {
		r.refresh(t, id)
	}
	if got := r.pair(t, c); got != "5/3" {
		t.Errorf("customer: %s, want 5/3 (open: 1,2,6 archived counted,7 no support row,8 merged-away counted; breached: 1,6,8)", got)
	}
	if r.pair(t, other) != "1/1" || r.pair(t, empty) != "0/0" {
		t.Errorf("other %s empty %s", r.pair(t, other), r.pair(t, empty))
	}
}

func TestCounterEqualsTheLiveSummary(t *testing.T) {
	r := newRig(t, "ceq", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	seedIssues(t, r, c.ID().String())
	r.refresh(t, c.ID())
	s, err := r.svc.Summary(r.ctx, r.actor("viewer"), c.Slug())
	if err != nil {
		t.Fatal(err)
	}
	if got := r.pair(t, c.ID()); got != fmt.Sprintf("%d/%d", s.OpenIssueCount, s.BreachedOpenCount) || got != "3/1" {
		t.Fatalf("counters %s, summary %d/%d", got, s.OpenIssueCount, s.BreachedOpenCount)
	}
}

func TestRefreshIsIdempotentAndSilent(t *testing.T) {
	r, c := counterRig(t, "cidem")
	r.addIssue(t, 1, q(c), "started", "", "breached")
	silent := func() string {
		return r.ownerStr(t, `SELECT (SELECT count(*) FROM outbox WHERE workspace_id = $1)::text || '/' || (SELECT count(*) FROM change_log WHERE workspace_id = $1)::text || '/' || (SELECT count(*) FROM audit_log WHERE workspace_id = $1)::text`, r.ws)
	}
	before, ver := silent(), r.counterSnap(t)
	if res := r.refresh(t, c); res != customers.RefreshUpdated {
		t.Fatalf("first run %v", res)
	}
	if res := r.refresh(t, c); res != customers.RefreshUnchanged {
		t.Fatalf("second run %v", res)
	}
	if silent() != before {
		t.Fatalf("events, change rows or audit rows written: %s -> %s", before, silent())
	}
	if !strings.Contains(ver, ":v1") || !strings.Contains(r.counterSnap(t), "Acme:1:1:v1") {
		t.Fatalf("version moved: %s -> %s", ver, r.counterSnap(t))
	}
}

func TestRefreshOfMissingDeletedAndLockedCustomer(t *testing.T) {
	r, c := counterRig(t, "clock")
	if res := r.refresh(t, uuid.New()); res != customers.RefreshMissing {
		t.Fatalf("missing %v", res)
	}
	holder := r.ownerConn(t)
	tx, err := holder.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(bg, `SELECT 1 FROM customers WHERE id = $1 FOR UPDATE`, c); err != nil {
		t.Fatal(err)
	}
	if res := r.refresh(t, c); res != customers.RefreshLocked {
		t.Fatalf("locked %v", res)
	}
	job := customers.RefreshJob{DB: r.h}
	if err = job.Run(bg, jobs.Run{Workspace: r.ws, Payload: []byte(`{"customer_id":"` + c.String() + `"}`)}); err != customers.ErrRefreshRetryLater {
		t.Fatalf("job on a locked row: %v", err)
	}
	_ = tx.Rollback(bg)
	r.owner(t, `UPDATE customers SET deleted_at = now() WHERE id = '`+c.String()+`'`)
	if res := r.refresh(t, c); res != customers.RefreshMissing {
		t.Fatalf("deleted %v", res)
	}
}

func TestRefreshJobRejectsBadPayloadAndRunsFromThePayload(t *testing.T) {
	r, c := counterRig(t, "cpay")
	r.addIssue(t, 1, q(c), "started", "", "")
	job := customers.RefreshJob{DB: r.h}
	if err := job.Run(bg, jobs.Run{Workspace: r.ws, Payload: []byte(`{}`)}); err != customers.ErrBadCounters {
		t.Fatal(err)
	}
	if err := job.Run(bg, jobs.Run{Workspace: r.ws, Payload: []byte(`{"customer_id":"` + c.String() + `"}`)}); err != nil || r.pair(t, c) != "1/0" {
		t.Fatal(err, r.pair(t, c))
	}
}
