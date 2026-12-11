//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

// F14-44: constraints and triggers of the customers and sla modules.
func TestF14BaseCustomerAndSLARules(t *testing.T) {
	e := setup(t)
	e.f14Fixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	exec := func(q string) error { _, err := su.Exec(ctx, strings.ReplaceAll(q, ":WS:", wsA.String())); return err }
	// customers: one default tier, one primary contact, unique slug and live name, ARR needs a currency
	expectRefused(t, "second default tier", exec(`INSERT INTO customer_tiers (id, workspace_id, key, name, sort_key, is_default) VALUES (gen_random_uuid(), ':WS:', 'gold', 'Gold', 'b', true)`), "23505")
	expectRefused(t, "second primary contact", exec(`INSERT INTO customer_contacts (id, workspace_id, customer_id, email, is_primary) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'cu1')::uuid, 'b@acme.test', true)`), "23505")
	expectRefused(t, "one organisation per user", exec(`INSERT INTO customer_contacts (id, workspace_id, customer_id, email, user_id) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'cu1')::uuid, 'u@acme.test', md5(':WS:' || 'u3')::uuid), (gen_random_uuid(), ':WS:', md5(':WS:' || 'cu2')::uuid, 'u@beta.test', md5(':WS:' || 'u3')::uuid)`), "23505")
	expectRefused(t, "duplicate customer name", exec(`INSERT INTO customers (id, workspace_id, name, slug) VALUES (gen_random_uuid(), ':WS:', 'ACME', 'acme-2')`), "23505")
	expectRefused(t, "arr without currency", exec(`UPDATE customers SET arr_cents = 100 WHERE id = md5(':WS:' || 'cu1')::uuid`), "23514")
	expectRefused(t, "bad domain", exec(`INSERT INTO customer_domains (id, workspace_id, customer_id, domain) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'cu1')::uuid, 'no-tld')`), "23514")
	expectRefused(t, "customer of another workspace", exec(`INSERT INTO customer_notes (id, workspace_id, customer_id, author_id, body_json, body_text) VALUES (gen_random_uuid(), ':WS:', md5('`+wsB.String()+`' || 'cu1')::uuid, md5(':WS:' || 'u3')::uuid, '{}', 'x')`), "23503")
	// a merge: one live merge per source, a merged customer cascades its history
	m := `INSERT INTO customer_merges (id, workspace_id, source_customer_id, target_customer_id, performed_by_id, source_snapshot) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'cu2')::uuid, md5(':WS:' || 'cu1')::uuid, md5(':WS:' || 'u3')::uuid, '{}')`
	if err := exec(m); err != nil {
		t.Fatal(err)
	}
	expectRefused(t, "second live merge of one source", exec(m), "23505")
	expectRefused(t, "merge into itself", exec(`INSERT INTO customer_merges (id, workspace_id, source_customer_id, target_customer_id, performed_by_id, source_snapshot, state) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'cu1')::uuid, md5(':WS:' || 'cu1')::uuid, md5(':WS:' || 'u3')::uuid, '{}', 'failed')`), "23514")
	// sla: calendars
	exec(`INSERT INTO calendars (id, workspace_id, name, time_zone, is_24x7) VALUES (md5(':WS:' || 'cal2')::uuid, ':WS:', 'Biz', 'UTC', false)`)
	expectRefused(t, "calendar without hours is refused at commit", exec(`INSERT INTO calendars (id, workspace_id, name, time_zone, is_24x7) VALUES (md5(':WS:' || 'cal3')::uuid, ':WS:', 'NoHours', 'UTC', false)`), "23514")
	hours := func(tag string, s, en int) error {
		return exec(`INSERT INTO calendar_hours (id, workspace_id, calendar_id, weekday, start_minute, end_minute) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || '` + tag + `')::uuid, 1, ` + itoa(s) + `, ` + itoa(en) + `)`)
	}
	if err := exec(`INSERT INTO calendars (id, workspace_id, name, time_zone, is_24x7) VALUES (md5(':WS:' || 'cal4')::uuid, ':WS:', 'Biz4', 'UTC', false);
	  INSERT INTO calendar_hours (id, workspace_id, calendar_id, weekday, start_minute, end_minute) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'cal4')::uuid, 1, 540, 750)`); err != nil {
		t.Errorf("calendar with hours in one transaction: %v", err)
	}
	expectRefused(t, "overlapping hours", hours("cal4", 700, 900), "23P01")
	if err := hours("cal4", 750, 900); err != nil {
		t.Errorf("adjacent hours: %v", err)
	}
	expectRefused(t, "hours end before start", hours("cal4", 900, 800), "23514")
	expectRefused(t, "second default calendar", exec(`INSERT INTO calendars (id, workspace_id, name, time_zone, is_24x7, is_default) VALUES (gen_random_uuid(), ':WS:', 'D2', 'UTC', true, true)`), "23505")
	// policies are immutable per version and one default per scope
	expectRefused(t, "version update", exec(`UPDATE sla_policy_versions SET change_note = 'x'`), "23514")
	if err := exec(`INSERT INTO sla_overrides (id, workspace_id, issue_sla_id, issue_id, action, reason, actor_id, before, after) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'isla')::uuid, md5(':WS:' || 'is1')::uuid, 'stop', 'because', md5(':WS:' || 'u3')::uuid, '{}', '{}')`); err != nil {
		t.Fatal(err)
	}
	expectRefused(t, "override update", exec(`UPDATE sla_overrides SET reason = 'x'`), "23514")
	expectRefused(t, "second default policy", exec(`UPDATE sla_policies SET is_default = true; INSERT INTO sla_policies (id, workspace_id, name, is_default) VALUES (gen_random_uuid(), ':WS:', 'P2', true)`), "23505")
	expectRefused(t, "target without a duration", exec(`INSERT INTO sla_targets (id, workspace_id, policy_version_id, priority) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'polv')::uuid, 1)`), "23514")
	expectRefused(t, "version scope rule without a version", exec(`INSERT INTO sla_pause_rules (id, workspace_id, scope, kind, reason_key, filter) VALUES (gen_random_uuid(), ':WS:', 'policy_version', 'filter', 'custom', '{}')`), "23514")
	// timers: state shape, one per issue and metric, one open pause
	expectRefused(t, "paused without paused_since", exec(`UPDATE issue_sla SET state = 'paused', next_check_at = NULL`), "23514")
	expectRefused(t, "second timer of a metric", exec(`INSERT INTO issue_sla (id, workspace_id, issue_id, metric, policy_id, policy_version_id, calendar_id, calendar_version, time_mode, target_s, started_at) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'is1')::uuid, 'resolution', md5(':WS:' || 'pol')::uuid, md5(':WS:' || 'polv')::uuid, md5(':WS:' || 'cal')::uuid, 1, 'business', 60, now())`), "23505")
	p := `INSERT INTO issue_sla_pauses (id, workspace_id, issue_sla_id, issue_id, paused_at, reason_key) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'isla')::uuid, md5(':WS:' || 'is1')::uuid, now(), 'manual')`
	if err := exec(p); err != nil {
		t.Fatal(err)
	}
	expectRefused(t, "second open pause", exec(p), "23505")
	expectRefused(t, "override reason too short", exec(`INSERT INTO sla_overrides (id, workspace_id, issue_sla_id, issue_id, action, reason, actor_id, before, after) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'isla')::uuid, md5(':WS:' || 'is1')::uuid, 'stop', 'no', md5(':WS:' || 'u3')::uuid, '{}', '{}')`), "23514")
}
