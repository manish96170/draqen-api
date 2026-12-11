//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// F14-44: tenant isolation as draqen_app (rows of the other workspace are invisible and cannot be written) and the restrictive member-type guard: internal data is invisible to a
// customer, a guest and a connection without a member type, while customers, tiers and contacts keep the tenant policy only.
func TestF14BaseRLSAndGuards(t *testing.T) {
	e := setup(t)
	e.f14Fixture(t)
	ctx := context.Background()
	count := func(ws uuid.UUID, mt, q string, args ...any) int {
		tx, done := issTx(e, t, ws, idOf(ws, "u3"), mt)
		defer done()
		var n int
		if err := tx.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	tenant := []string{"calendars", "customer_tiers", "customers", "customer_contacts", "customer_notes", "customer_requests", "sla_policies", "sla_policy_versions", "issue_sla",
		"csat_survey_templates", "csat_surveys", "intake_sources", "email_addresses", "email_messages", "canned_responses", "macros"}
	for _, tb := range tenant {
		if n := count(wsA, "internal", `SELECT count(*) FROM `+tb); n < 1 {
			t.Errorf("%s: tenant A sees %d rows", tb, n)
		}
		if n := count(wsA, "internal", `SELECT count(*) FROM `+tb+` WHERE workspace_id = $1`, wsB); n != 0 {
			t.Errorf("%s: tenant A sees %d rows of tenant B", tb, n)
		}
		tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
		tag, err := tx.Exec(ctx, `UPDATE `+tb+` SET workspace_id = workspace_id WHERE workspace_id = $1`, wsB)
		done()
		if sqlState(err) == "42501" {
			continue
		}
		if err != nil || tag.RowsAffected() != 0 {
			t.Errorf("%s: tenant A updated %d rows of tenant B (%v)", tb, tag.RowsAffected(), err)
		}
	}
	tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
	_, err := tx.Exec(ctx, `INSERT INTO macros (id, workspace_id, scope, name, actions, sort_key) VALUES (gen_random_uuid(), $1, 'workspace', 'x', '[]', 'a')`, wsB)
	done()
	if sqlState(err) != "42501" {
		t.Errorf("insert for another workspace: %v", err)
	}
	// customer-visible by the tenant policy only: the organisation data a customer reads through the API projection
	for _, tb := range []string{"customers", "customer_tiers", "customer_contacts"} {
		for _, mt := range []string{"customer", "guest"} {
			if n := count(wsA, mt, `SELECT count(*) FROM `+tb); n < 1 {
				t.Errorf("%s: member type %q sees %d rows", tb, mt, n)
			}
		}
	}
	// internal only: the guard hides every row from customers, guests and a missing member type
	for _, tb := range append([]string{"customer_health_configs", "customer_request_issues", "customer_merges", "calendar_hours", "holidays", "issue_sla_pauses", "sla_overrides", "email_loop_state", "presence"}, tenantInternal...) {
		for _, mt := range []string{"customer", "guest"} {
			if n := count(wsA, mt, `SELECT count(*) FROM `+tb); n != 0 {
				t.Errorf("%s: member type %q sees %d rows", tb, mt, n)
			}
		}
	}
	// the survey rows stay with the tenant policy (the customer answers in the ticket)
	if n := count(wsA, "customer", `SELECT count(*) FROM csat_surveys`); n != 1 {
		t.Errorf("customer sees %d surveys, want 1", n)
	}
}

var tenantInternal = []string{"customer_notes", "customer_requests", "calendars", "sla_policies", "sla_policy_versions", "issue_sla", "csat_survey_templates", "intake_sources", "email_addresses",
	"email_messages", "canned_responses", "macros"}
