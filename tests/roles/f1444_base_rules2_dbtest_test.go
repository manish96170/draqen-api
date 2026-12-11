//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

// F14-44: constraints and triggers of the email and desk modules.
func TestF14BaseEmailAndDeskRules(t *testing.T) {
	e := setup(t)
	e.f14Fixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	exec := func(q string) error { _, err := su.Exec(ctx, strings.ReplaceAll(q, ":WS:", wsA.String())); return err }
	// global keys: an address belongs to one workspace of the instance, a message header once per workspace and direction
	expectRefused(t, "address of another workspace", exec(`INSERT INTO intake_sources (id, workspace_id, kind, name, team_id) VALUES (md5('`+wsB.String()+`' || 'src2')::uuid, '`+wsB.String()+`', 'email', 'S2', md5('`+wsB.String()+`' || 't1')::uuid);
	  INSERT INTO email_addresses (id, workspace_id, intake_source_id, address, inbound_mode) VALUES (gen_random_uuid(), '`+wsB.String()+`', md5('`+wsB.String()+`' || 'src2')::uuid, 'support-' || substr(md5(':WS:'), 1, 10) || '@f14.test', 'ses')`), "23505")
	expectRefused(t, "duplicate message header", exec(`INSERT INTO email_messages (id, workspace_id, direction, status, message_id_header, from_address, received_at) VALUES (gen_random_uuid(), ':WS:', 'in', 'received', 'm1-' || ':WS:', 'x@y.test', now())`), "23505")
	expectRefused(t, "status of the wrong direction", exec(`INSERT INTO email_messages (id, workspace_id, direction, status, message_id_header, from_address, received_at) VALUES (gen_random_uuid(), ':WS:', 'in', 'sent', 'm2', 'x@y.test', now())`), "23514")
	expectRefused(t, "inbound without arrival time", exec(`INSERT INTO email_messages (id, workspace_id, direction, status, message_id_header, from_address) VALUES (gen_random_uuid(), ':WS:', 'in', 'received', 'm3', 'x@y.test')`), "23514")
	expectRefused(t, "slack source without integration", exec(`INSERT INTO intake_sources (id, workspace_id, kind, name, team_id) VALUES (gen_random_uuid(), ':WS:', 'slack', 'S', md5(':WS:' || 't1')::uuid)`), "23514")
	// the core columns of a message never change, the delivery columns do, the raw reference can be cleared
	expectRefused(t, "subject change", exec(`UPDATE email_messages SET subject = 'x'`), "23514")
	expectRefused(t, "importance without mark time", exec(`UPDATE email_messages SET importance = 'keep'`), "23514")
	if err := exec(`UPDATE email_messages SET status = 'processed', importance = 'keep', marked_at = now(), raw_s3_key = NULL`); err != nil {
		t.Errorf("status update: %v", err)
	}
	// suppression: one live row per address, a released one stays
	s := `INSERT INTO email_suppressions (id, workspace_id, address, reason) VALUES (gen_random_uuid(), ':WS:', 'bounce@y.test', 'bounce_hard')`
	if err := exec(s); err != nil {
		t.Fatal(err)
	}
	expectRefused(t, "second live suppression", exec(s), "23505")
	exec(`UPDATE email_suppressions SET released_at = now()`)
	if err := exec(s); err != nil {
		t.Errorf("suppression after release: %v", err)
	}
	// desk: scopes, shortcuts, one open survey per issue, immutable responses, unique answer
	expectRefused(t, "team scope without team", exec(`INSERT INTO canned_responses (id, workspace_id, scope, title, default_language, sort_key) VALUES (gen_random_uuid(), ':WS:', 'team', 'T', 'en', 'b')`), "23514")
	cr := `INSERT INTO canned_responses (id, workspace_id, scope, title, default_language, sort_key, shortcut) VALUES (gen_random_uuid(), ':WS:', 'workspace', 'S', 'en', 'c', 'hello')`
	if err := exec(cr); err != nil {
		t.Fatal(err)
	}
	expectRefused(t, "duplicate workspace shortcut", exec(cr), "23505")
	expectRefused(t, "second open survey", exec(`INSERT INTO csat_surveys (id, workspace_id, issue_id, template_id, team_id, language_code, scheduled_at, expires_at, token_hash) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'is1')::uuid, md5(':WS:' || 'cst')::uuid, md5(':WS:' || 't1')::uuid, 'en', now(), now(), decode(md5('a'), 'hex') || decode(md5('b'), 'hex'))`), "23505")
	r := `INSERT INTO csat_responses (id, workspace_id, survey_id, issue_id, team_id, score, source) VALUES (gen_random_uuid(), ':WS:', md5(':WS:' || 'cs1')::uuid, md5(':WS:' || 'is1')::uuid, md5(':WS:' || 't1')::uuid, 5, 'in_ticket')`
	if err := exec(r); err != nil {
		t.Fatal(err)
	}
	expectRefused(t, "second response", exec(r), "23505")
	expectRefused(t, "response update", exec(`UPDATE csat_responses SET score = 1`), "23514")
	expectRefused(t, "score out of range", exec(strings.Replace(r, ", 5, 'in_ticket'", ", 6, 'in_ticket'", 1)), "23514")
	if err := exec(`DELETE FROM csat_surveys`); err != nil {
		t.Errorf("deleting a survey must remove its response: %v", err)
	}
}
