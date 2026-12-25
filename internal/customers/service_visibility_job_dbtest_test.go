//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func (r *rig) visJob(t *testing.T, c uuid.UUID, p customers.VisibilityPayload, attempt int, batch int) error {
	t.Helper()
	p.CustomerID = c
	raw, _ := json.Marshal(p)
	return customers.VisibilityJob{DB: r.h, Batch: batch}.Run(r.ctx, jobs.Run{Workspace: r.ws, Payload: raw, Attempt: attempt, Progress: func(int, int) {}})
}

func (r *rig) issueEvents(t *testing.T) int {
	return r.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'issue.visibility_changed'`, r.ws)
}

func TestVisibilityJobHideLabelFlipsAreAnnouncedOncePerAttemptAndSecurityLevelsAreSkipped(t *testing.T) {
	r, c := counterRig(t, "vjob")
	for i := 1; i <= 5; i++ {
		r.addIssue(t, i, q(c), "started", "visibility='customer_shared'", "")
	}
	r.addIssue(t, 6, q(c), "started", "visibility='internal'", "")
	r.addIssue(t, 7, q(c), "started", "visibility='customer_shared'", "")
	lab := uuid.New()
	r.owner(t, `INSERT INTO labels (id, workspace_id, name) VALUES ('`+lab.String()+`', ':WS:', 'hide');
INSERT INTO issue_labels (workspace_id, issue_id, label_id) VALUES (':WS:', md5(':WS:ci2')::uuid, '`+lab.String()+`'), (':WS:', md5(':WS:ci4')::uuid, '`+lab.String()+`');
INSERT INTO security_levels (id, workspace_id, key, name, created_by_id) VALUES (md5(':WS:sl')::uuid, ':WS:', 'sec', '{"en":"S"}', '`+r.user("admin").String()+`');
ALTER TABLE issues DISABLE TRIGGER issues_security_guard; UPDATE issues SET security_level_id = md5(':WS:sl')::uuid WHERE id = md5(':WS:ci4')::uuid; ALTER TABLE issues ENABLE TRIGGER issues_security_guard;
UPDATE customers SET hide_label_id = '`+lab.String()+`' WHERE id = '`+c.String()+`'`)
	if err := r.visJob(t, c, customers.VisibilityPayload{Version: 2}, 1, 2); err != nil {
		t.Fatal(err)
	}
	if n := r.issueEvents(t); n != 1 {
		t.Fatalf("%d events: only issue 2 (hidden by the label, shared) flips; issue 4 is under a security level; 6 was never visible", n)
	}
	if err := r.visJob(t, c, customers.VisibilityPayload{Version: 2}, 2, 2); err != nil || r.issueEvents(t) != 2 {
		t.Fatalf("a retry attempt: %v, %d events", err, r.issueEvents(t))
	}
	if err := r.visJob(t, c, customers.VisibilityPayload{Version: 2, Previous: customers.VisibilitySettings{HideLabelID: &lab}}, 3, 2); err != nil || r.issueEvents(t) != 2 {
		t.Fatalf("an unchanged label announced something: %v", err)
	}
	got := r.ownerStr(t, `SELECT (envelope::jsonb)->'payload'->>'cause' || '|' || ((envelope::jsonb)->'payload'->>'is_visible_to_customer') || '|' || ((envelope::jsonb)->'audience'->'customer_ids')::text
 FROM outbox WHERE workspace_id = $1 AND type = 'issue.visibility_changed' LIMIT 1`, r.ws)
	if got != "hide_label|false|[\""+c.String()+"\"]" {
		t.Fatalf("envelope: %s", got)
	}
}
