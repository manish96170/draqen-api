//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

// F14-44: the deferred foreign keys (option (b) of the design note) exist and are validated, and they bind: tenant composite keys, SET NULL of the column on delete.
func TestF14BaseDeferredForeignKeys(t *testing.T) {
	e := setup(t)
	for _, k := range []string{"domain_join_rules.fk_domain_join_rules_customer_id", "workspace_members.fk_workspace_members_customer_id", "invitations.fk_invitations_customer_id",
		"groups.fk_groups_customer_id", "view_as_sessions.fk_view_as_sessions_target_customer_id", "issue_shares.fk_issue_shares_customer_id", "issues.fk_issues_customer_id",
		"issues.fk_issues_requester_contact_id", "documents.fk_documents_customer_id", "share_links.fk_share_links_restrict_customer_id", "glossaries.fk_glossaries_customer_id",
		"team_issue_types.fk_team_issue_types_sla_policy_id", "customer_requests.fk_customer_requests_source_email_message_id", "comments.fk_comments_email_message_id",
		"issues.fk_issues_intake_source_id"} {
		p := strings.SplitN(k, ".", 2)
		if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = $1::regclass AND conname = $2 AND convalidated AND contype = 'f'`, p[0], p[1]); len(n) != 1 {
			t.Errorf("%s is missing or not validated", k)
		}
	}
	if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = 'sla_policies'::regclass AND conname = 'fk_sla_policies_current_version_id' AND convalidated AND condeferrable AND condeferred`); len(n) != 1 {
		t.Error("sla_policies.current_version_id is missing, not validated or not deferred")
	}
	e.f14Fixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	exec := func(q string) error { _, err := su.Exec(ctx, strings.ReplaceAll(q, ":WS:", wsA.String())); return err }
	// an issue points at a customer and a contact of its own workspace only; a deleted customer nulls the column and keeps the issue
	if err := exec(`UPDATE issues SET customer_id = md5(':WS:' || 'cu1')::uuid, requester_contact_id = md5(':WS:' || 'cc1')::uuid WHERE id = md5(':WS:' || 'is1')::uuid`); err != nil {
		t.Fatal(err)
	}
	expectRefused(t, "issue to a customer of another workspace", exec(`UPDATE issues SET customer_id = md5('`+wsB.String()+`' || 'cu1')::uuid WHERE id = md5(':WS:' || 'is1')::uuid`), "23503")
	if err := exec(`DELETE FROM customer_contacts WHERE id = md5(':WS:' || 'cc1')::uuid; DELETE FROM customers WHERE id = md5(':WS:' || 'cu1')::uuid`); err != nil {
		t.Fatal(err)
	}
	if n := column(t, e, `SELECT 'x' FROM issues WHERE id = md5($1 || 'is1')::uuid AND customer_id IS NULL AND requester_contact_id IS NULL`, wsA.String()); len(n) != 1 {
		t.Errorf("the issue lost its row or kept the customer")
	}
	// a deleted intake source nulls the issue column
	if err := exec(`UPDATE issues SET intake_source_id = md5(':WS:' || 'src')::uuid WHERE id = md5(':WS:' || 'is1')::uuid; DELETE FROM email_addresses; DELETE FROM intake_sources`); err != nil {
		t.Fatal(err)
	}
	if n := column(t, e, `SELECT 'x' FROM issues WHERE id = md5($1 || 'is1')::uuid AND intake_source_id IS NULL`, wsA.String()); len(n) != 1 {
		t.Errorf("the issue kept a deleted intake source")
	}
}
