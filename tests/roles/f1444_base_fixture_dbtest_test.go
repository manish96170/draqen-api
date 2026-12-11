//go:build dbtest

package roles

import (
	"testing"

	"github.com/google/uuid"
)

// f14Fixture: one row of each family of F14-44 per workspace (u3 is an internal member, t1 the team, is1 the issue of the issues fixture). Keys are md5(ws || tag).
const f14Fixture = `
INSERT INTO calendars (id, workspace_id, name, time_zone, is_24x7, is_default) VALUES (md5(':WS:' || 'cal')::uuid, ':WS:', 'Cal', 'UTC', true, true);
INSERT INTO customer_tiers (id, workspace_id, key, name, sort_key, is_default) VALUES (md5(':WS:' || 'tier')::uuid, ':WS:', 'std', 'Standard', 'a', true);
INSERT INTO customers (id, workspace_id, name, slug, tier_id) VALUES (md5(':WS:' || 'cu1')::uuid, ':WS:', 'Acme', 'acme', md5(':WS:' || 'tier')::uuid), (md5(':WS:' || 'cu2')::uuid, ':WS:', 'Beta', 'beta', NULL);
INSERT INTO customer_contacts (id, workspace_id, customer_id, email, is_primary) VALUES (md5(':WS:' || 'cc1')::uuid, ':WS:', md5(':WS:' || 'cu1')::uuid, 'a@acme.test', true);
INSERT INTO customer_notes (id, workspace_id, customer_id, author_id, body_json, body_text) VALUES (md5(':WS:' || 'cn1')::uuid, ':WS:', md5(':WS:' || 'cu1')::uuid, md5(':WS:' || 'u3')::uuid, '{}', 'n');
INSERT INTO customer_requests (id, workspace_id, customer_id, body_json, body_text) VALUES (md5(':WS:' || 'cr1')::uuid, ':WS:', md5(':WS:' || 'cu1')::uuid, '{}', 'r');
INSERT INTO sla_policies (id, workspace_id, name) VALUES (md5(':WS:' || 'pol')::uuid, ':WS:', 'Standard');
INSERT INTO sla_policy_versions (id, workspace_id, policy_id, version, created_by_id) VALUES (md5(':WS:' || 'polv')::uuid, ':WS:', md5(':WS:' || 'pol')::uuid, 1, md5(':WS:' || 'u3')::uuid);
INSERT INTO issue_sla (id, workspace_id, issue_id, metric, policy_id, policy_version_id, calendar_id, calendar_version, time_mode, target_s, started_at, state, next_check_at)
  VALUES (md5(':WS:' || 'isla')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, 'resolution', md5(':WS:' || 'pol')::uuid, md5(':WS:' || 'polv')::uuid, md5(':WS:' || 'cal')::uuid, 1, 'business', 3600, now(), 'running', now() - interval '1 hour');
INSERT INTO csat_survey_templates (id, workspace_id, name, question) VALUES (md5(':WS:' || 'cst')::uuid, ':WS:', 'Default', '{"en":"?"}');
INSERT INTO csat_surveys (id, workspace_id, issue_id, template_id, team_id, language_code, scheduled_at, expires_at, token_hash)
  VALUES (md5(':WS:' || 'cs1')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'cst')::uuid, md5(':WS:' || 't1')::uuid, 'en', now() - interval '1 hour', now() + interval '14 days', decode(md5(':WS:'), 'hex') || decode(md5('x'), 'hex'));
INSERT INTO intake_sources (id, workspace_id, kind, name, team_id) VALUES (md5(':WS:' || 'src')::uuid, ':WS:', 'email', 'Support', md5(':WS:' || 't1')::uuid);
INSERT INTO email_addresses (id, workspace_id, intake_source_id, address, inbound_mode) VALUES (md5(':WS:' || 'ea')::uuid, ':WS:', md5(':WS:' || 'src')::uuid, 'support-' || substr(md5(':WS:'), 1, 10) || '@f14.test', 'ses');
INSERT INTO email_messages (id, workspace_id, direction, status, message_id_header, from_address, received_at, provider, provider_message_id)
  VALUES (md5(':WS:' || 'em1')::uuid, ':WS:', 'in', 'received', 'm1-' || ':WS:', 'c@acme.test', now(), 'ses', 'pm-' || ':WS:');
INSERT INTO canned_responses (id, workspace_id, scope, title, default_language, sort_key) VALUES (md5(':WS:' || 'cr')::uuid, ':WS:', 'workspace', 'Hi', 'en', 'a');
INSERT INTO macros (id, workspace_id, scope, name, actions, sort_key) VALUES (md5(':WS:' || 'mc')::uuid, ':WS:', 'workspace', 'M', '[]', 'a');
`

func (e *env) f14Fixture(t *testing.T) {
	t.Helper()
	e.issuesFixtureRows(t)
	for _, ws := range []uuid.UUID{wsA, wsB} {
		planExec(t, e, ws, f14Fixture)
	}
}
