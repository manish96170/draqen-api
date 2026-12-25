//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

// P1-4: linked_issue_count counts only the linked issues the actor may read: an actor with no issue.read learns no number, no actor counts anything while the L1b layer has no provider (fail closed:
// a security level or a private team can never be counted), and the count is 0 for every persona.
func TestLinkedIssueCountFollowsIssueVisibility(t *testing.T) {
	r := newRig(t, "p14", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	seedIssues(t, r, c.ID().String())
	team := uid("team/linked/1").String()
	r.owner(t, `INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES ('`+team+`', ':WS:', 'ONE', 'One', 'b');
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES (':WS:', '`+team+`', md5(':WS:it')::uuid, md5(':WS:wf')::uuid);
INSERT INTO team_counters (workspace_id, team_id, next_number) VALUES (':WS:', '`+team+`', 100);
UPDATE issues SET team_id = '`+team+`', number = number + 50 WHERE number IN (1, 2);
INSERT INTO customer_requests (id, workspace_id, customer_id, body_json, body_text) VALUES (md5(':WS:rq')::uuid, ':WS:', '`+c.ID().String()+`', '{}', 'b');
INSERT INTO customer_request_issues (workspace_id, request_id, issue_id, customer_id) SELECT ':WS:', md5(':WS:rq')::uuid, i.id, '`+c.ID().String()+`' FROM issues i WHERE i.customer_id = '`+c.ID().String()+`'`)
	r.owner(t, `INSERT INTO security_levels (id, workspace_id, key, name, created_by_id) VALUES (md5(':WS:sl')::uuid, ':WS:', 'secret', '{"en":"S"}', '`+r.user("admin").String()+`')`)
	// the guard lets only draqen_security_assign set a level; the fixture, as the schema owner, switches it off for this one statement
	r.owner(t, `ALTER TABLE issues DISABLE TRIGGER issues_security_guard; UPDATE issues SET security_level_id = md5(':WS:sl')::uuid WHERE number = 3; ALTER TABLE issues ENABLE TRIGGER issues_security_guard`)
	count := func(tag string) int {
		s, err := r.svc.Summary(r.ctx, r.actor(tag), c.Slug())
		if err != nil {
			t.Fatalf("%s: %v", tag, err)
		}
		if s.LinkedIssueCount == nil {
			return 0
		}
		return *s.LinkedIssueCount
	}
	if got := count("issuer"); got != 0 {
		t.Errorf("team-scoped issue.read counts %d, want 0 (the fallback cannot apply a team scope)", got)
	}
	if got := count("viewer"); got != 0 {
		t.Errorf("no issue.read counts %d, want 0", got)
	}
	// a linked issue in a PRIVATE team: no actor may count it through any fallback; until the platform has the L1b provider the count is 0 for everyone
	r.owner(t, `UPDATE teams SET is_private = true WHERE id = '`+team+`'`)
	for _, tag := range []string{"adminiss", "admin", "issuer", "viewer"} {
		if got := count(tag); got != 0 {
			t.Errorf("%s counts %d linked issues, want 0 (fail closed: a private-team issue must never be counted)", tag, got)
		}
	}
}
