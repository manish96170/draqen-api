//go:build dbtest

package customers_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func seedIssues(t *testing.T, r *rig, cust string) {
	t.Helper()
	r.owner(t, `INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (md5(':WS:t')::uuid, ':WS:', 'SUM', 'S', 'a');
INSERT INTO issue_types (id, workspace_id, key, name, plural_name) VALUES (md5(':WS:it')::uuid, ':WS:', 'bug', '{"en":"B"}', '{"en":"Bs"}');
INSERT INTO workflows (id, workspace_id, name_i18n, name_default, seed_key) VALUES (md5(':WS:wf')::uuid, ':WS:', '{"en":"S"}', 'S', 'software');
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, is_default, sort_key) VALUES
  (md5(':WS:st-started')::uuid, ':WS:', md5(':WS:wf')::uuid, '{"en":"S"}', 'S', 'started', false, 'a'), (md5(':WS:st-unstarted')::uuid, ':WS:', md5(':WS:wf')::uuid, '{"en":"U"}', 'U', 'unstarted', true, 'b'),
  (md5(':WS:st-completed')::uuid, ':WS:', md5(':WS:wf')::uuid, '{"en":"C"}', 'C', 'completed', false, 'c'), (md5(':WS:st-canceled')::uuid, ':WS:', md5(':WS:wf')::uuid, '{"en":"X"}', 'X', 'canceled', false, 'd');
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES (':WS:', md5(':WS:t')::uuid, md5(':WS:it')::uuid, md5(':WS:wf')::uuid);
INSERT INTO team_counters (workspace_id, team_id, next_number) VALUES (':WS:', md5(':WS:t')::uuid, 100);
INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, customer_id, completed_at, created_at)
SELECT md5(':WS:i' || v.g)::uuid, ':WS:', md5(':WS:t')::uuid, v.g, md5(':WS:it')::uuid, 'i' || v.g, md5(':WS:st-' || v.cat)::uuid, v.cat, 'k' || v.g, '`+cust+`',
  CASE WHEN v.cat = 'completed' THEN now() - interval '2 days' END, now() - interval '3 days'
FROM (VALUES (1, 'started'), (2, 'started'), (3, 'unstarted'), (4, 'completed'), (5, 'canceled')) v(g, cat);
INSERT INTO issue_support (workspace_id, issue_id, team_id, sla_state) SELECT ':WS:', i.id, i.team_id, CASE i.number WHEN 1 THEN 'breached' WHEN 2 THEN 'at_risk' ELSE 'ok' END FROM issues i WHERE i.customer_id = '`+cust+`';`)
}

func TestSummaryEqualsTheCountersAndHasNoFinancial(t *testing.T) {
	r := newRig(t, "summ", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme", ARRCents: ptr(int64(777000)), Currency: ptr("USD")})
	seedIssues(t, r, c.ID().String())
	r.owner(t, `UPDATE customers SET open_issue_count = 3, breached_open_count = 1, last_activity_at = now(), health_band = 'good' WHERE id = '`+c.ID().String()+`'`)
	s, err := r.svc.Summary(r.ctx, r.actor("viewer"), c.Slug())
	if err != nil {
		t.Fatal(err)
	}
	got, _ := r.svc.Get(r.ctx, r.actor("viewer"), customers.GetQuery{Ref: c.Slug()})
	if s.OpenIssueCount != 3 || s.BreachedOpenCount != 1 || s.AtRiskOpenCount != 1 || s.Closed30d != 1 || s.Opened30d != 5 {
		t.Fatalf("%+v", s)
	}
	m := keys(t, got)
	if string(m["open_issue_count"]) != "3" || string(m["breached_open_count"]) != "1" {
		t.Fatalf("summary differs from the counters: %v", m)
	}
	if v, _ := r.svc.Summary(r.ctx, r.actor("viewer"), c.Slug()); v.OpenRequests != nil || v.LinkedIssueCount != nil {
		t.Errorf("no customer_request.read: %+v", v)
	}
	s, err = r.svc.Summary(r.ctx, r.actor("reqreader"), c.Slug())
	if err != nil {
		t.Fatal(err)
	}
	sm := keys(t, s)
	for _, k := range []string{"open_issue_count", "breached_open_count", "at_risk_open_count", "waiting_on_customer_count", "closed_30d", "opened_30d", "open_requests",
		"linked_issue_count", "last_activity_at", "health_band", "csat_avg_90d"} {
		if _, ok := sm[k]; !ok {
			t.Errorf("missing %s", k)
		}
	}
	if len(sm) != 11 || contains(string(mustJSON(t, s)), "777000") {
		t.Errorf("%d keys", len(sm))
	}
	if _, err = r.svc.Summary(r.ctx, r.actor("nogrant"), c.Slug()); code(err) != string(apperr.CodeForbidden) {
		t.Errorf("%v", err)
	}
	if _, err = r.svc.Summary(r.ctx, r.actor("viewer"), "nope"); code(err) != string(apperr.CodeNotFound) {
		t.Errorf("%v", err)
	}
}

func (r *rig) event(t *testing.T, cust string, n int) {
	t.Helper()
	r.owner(t, `INSERT INTO customer_events (id, workspace_id, customer_id, event_type, actor_type, actor_id, payload, created_at)
SELECT md5(':WS:ev' || '`+cust+`' || g)::uuid, ':WS:', '`+cust+`', 'customer.updated', 'user', NULL, '{"changed":["name"]}', timestamptz '2026-12-01' + (g % 3 || ' hours')::interval
FROM generate_series(1, `+itoa(n)+`) g`)
}

func itoa(n int) string { return string(mustJSON2(n)) }

func mustJSON2(n int) []byte { b, _ := json.Marshal(n); return b }

func TestActivityKeysetPagesWithoutRepeatOrSkipAndBindsThePrincipal(t *testing.T) {
	r := newRig(t, "act", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	o := r.create(t, "admin", customers.CreateInput{Name: "Other"})
	r.event(t, c.ID().String(), 25)
	r.event(t, o.ID().String(), 3)
	seen, after := map[string]bool{}, ""
	for i := 0; i < 20; i++ {
		p, err := r.svc.Activity(r.ctx, r.actor("viewer"), customers.ActivityQuery{Ref: c.Slug(), First: 10, After: after})
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range p.Nodes {
			if seen[n.ID.String()] {
				t.Fatal("repeat")
			}
			seen[n.ID.String()] = true
			if strings.ReplaceAll(string(n.Data), " ", "") != `{"changed":["name"]}` || n.Actor.Type != "user" {
				t.Fatalf("%+v", n)
			}
		}
		if !p.PageInfo.HasNextPage {
			break
		}
		after = *p.PageInfo.EndCursor
	}
	if len(seen) != 25 {
		t.Fatalf("%d events", len(seen))
	}
	p, _ := r.svc.Activity(r.ctx, r.actor("viewer"), customers.ActivityQuery{Ref: c.Slug(), First: 2})
	tok := *p.PageInfo.EndCursor
	if _, err := r.svc.Activity(r.ctx, r.actor("admin"), customers.ActivityQuery{Ref: c.Slug(), First: 2, After: tok}); code(err) != customers.CodeCursorInvalid {
		t.Errorf("another principal: %v", err)
	}
	if _, err := r.svc.Activity(r.ctx, r.actor("viewer"), customers.ActivityQuery{Ref: o.Slug(), First: 2, After: tok}); code(err) != customers.CodeCursorInvalid {
		t.Errorf("another customer: %v", err)
	}
	if contains(tok, "2026") {
		t.Error("cursor holds a sort value")
	}
	empty, _ := r.svc.Activity(r.ctx, r.actor("viewer"), customers.ActivityQuery{Ref: o.Slug(), First: 50})
	_ = empty
	none := r.create(t, "admin", customers.CreateInput{Name: "Quiet"})
	e, _ := r.svc.Activity(r.ctx, r.actor("viewer"), customers.ActivityQuery{Ref: none.Slug()})
	if b := string(mustJSON(t, e)); b != `{"nodes":[],"page_info":{"has_next_page":false,"end_cursor":null}}` {
		t.Errorf("%s", b)
	}
	if _, err := r.svc.Activity(r.ctx, r.actor("nogrant"), customers.ActivityQuery{Ref: c.Slug()}); code(err) != string(apperr.CodeForbidden) {
		t.Errorf("%v", err)
	}
	if _, err := r.svc.Activity(r.ctx, r.actor("viewer"), customers.ActivityQuery{Ref: "nope"}); code(err) != string(apperr.CodeNotFound) {
		t.Errorf("%v", err)
	}
}
