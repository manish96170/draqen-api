//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// owner of every rule these tests write: user u1 of the identity fixture (users is global, so the key is the same for both workspaces).
var ownerLit = `'` + idOf(wsA, "u1").String() + `'`

var (
	insRule = `INSERT INTO rules (id, workspace_id, name, trigger_type, definition, definition_hash, sort_key, owner_id, run_as_type, run_as_role_id, is_template, is_enabled)
	  VALUES (` + idExpr + `, $1, $2, $3, $4::jsonb, '\x00', 'a', ` + ownerLit + `, $5, $6, $7, $8)`
	insIntg = `INSERT INTO integrations (id, workspace_id, type, name, scope_type, team_id, variant, base_url, auth_method, external_account_id, deleted_at)
	  VALUES (` + idExpr + `, $1, $2, 'n', $3, $4, $5, $6, 'token', $7, $8)`
	insRuleRun = `INSERT INTO rule_runs (id, created_at, workspace_id, rule_id, rule_version_no, trigger_type, chain_id, actor_type, run_as_type, status, skip_reason)
	  VALUES ($2, $3::text::timestamptz, $1, gen_random_uuid(), 1, 'issue_created', gen_random_uuid(), 'rule', 'system', $4, $5)`
)

// F00-U108: checks, partial unique indexes and composite foreign keys of rules and integrations, as the app role writes them.
func TestU108RulesAndIntegrations(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	tm, role := idOf(wsA, "t1"), idOf(wsA, "r_dev")
	d := `{"v":1}`
	runSeq(t, e, wsA, []cfgTry{
		{"rule", insRule, []any{wsA, "r1", "issue_created", d, "system", nil, false, false}, 1, ""},
		{"same name in other case", insRule, []any{wsA, "R1", "issue_created", d, "system", nil, false, false}, 0, "23505"},
		{"same name as a template", insRule, []any{wsA, "R1", "issue_created", d, "system", nil, true, false}, 1, ""},
		{"unknown trigger", insRule, []any{wsA, "r2", "bogus", d, "system", nil, false, false}, 0, "23514"},
		{"definition is not an object", insRule, []any{wsA, "r3", "schedule", `[]`, "system", nil, false, false}, 0, "23514"},
		{"role without a role id", insRule, []any{wsA, "r4", "schedule", d, "role", nil, false, false}, 0, "23514"},
		{"role with a role id", insRule, []any{wsA, "r4", "schedule", d, "role", role, false, false}, 1, ""},
		{"enabled template", insRule, []any{wsA, "r5", "schedule", d, "system", nil, true, true}, 0, "23514"},
		{"empty name", insRule, []any{wsA, "", "schedule", d, "system", nil, false, false}, 0, "23514"},
		{"rule of another workspace", insRule, []any{wsB, "r6", "schedule", d, "system", nil, false, false}, 0, "42501"},
		{"integration", insIntg, []any{wsA, "github", "workspace", nil, "cloud", nil, "acct", nil}, 1, ""},
		{"same account again", insIntg, []any{wsA, "github", "workspace", nil, "cloud", nil, "acct", nil}, 0, "23505"},
		{"same account, other type", insIntg, []any{wsA, "gitlab", "workspace", nil, "cloud", nil, "acct", nil}, 1, ""},
		{"same account after a soft delete", insIntg, []any{wsA, "github", "workspace", nil, "cloud", nil, "acct", "2026-01-01"}, 1, ""},
		{"team scope without a team", insIntg, []any{wsA, "slack", "team", nil, "cloud", nil, nil, nil}, 0, "23514"},
		{"workspace scope with a team", insIntg, []any{wsA, "slack", "workspace", tm, "cloud", nil, nil, nil}, 0, "23514"},
		{"team scope with a team", insIntg, []any{wsA, "slack", "team", tm, "cloud", nil, nil, nil}, 1, ""},
		{"self hosted without a base url", insIntg, []any{wsA, "gitlab", "workspace", nil, "self_hosted", nil, nil, nil}, 0, "23514"},
		{"self hosted over http", insIntg, []any{wsA, "gitlab", "workspace", nil, "self_hosted", "http://x", nil, nil}, 0, "23514"},
		{"self hosted over https", insIntg, []any{wsA, "gitlab", "workspace", nil, "self_hosted", "https://x", nil, nil}, 1, ""},
		{"unknown type", insIntg, []any{wsA, "bogus", "workspace", nil, "cloud", nil, nil, nil}, 0, "23514"},
	})
}

// Rows of one workspace cannot reach another through the composite foreign keys, and the run partitions take rows by month.
func TestU108ChildrenAndRuns(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	su, ctx := e.conn(t, "postgres", "draqen"), context.Background()
	var rA, rB, iA uuid.UUID
	for ws, p := range map[uuid.UUID]*uuid.UUID{wsA: &rA, wsB: &rB} {
		if err := su.QueryRow(ctx, `INSERT INTO rules (id, workspace_id, name, trigger_type, definition, definition_hash, sort_key, owner_id) VALUES (`+idExpr+`, $1, 'r', 'schedule', '{}', '\x00', 'a', `+ownerLit+`) RETURNING id`, ws).Scan(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := su.QueryRow(ctx, `INSERT INTO integrations (id, workspace_id, type, name, auth_method) VALUES (`+idExpr+`, $1, 'slack', 'n', 'oauth') RETURNING id`, wsA).Scan(&iA); err != nil {
		t.Fatal(err)
	}
	u, run := idOf(wsA, "u1"), uuid.New()
	acct := `INSERT INTO user_integration_accounts (id, workspace_id, user_id, integration_id, external_user_id) VALUES (` + idExpr + `, $1, $2, $3, $4)`
	runSeq(t, e, wsA, []cfgTry{
		{"schedule", `INSERT INTO rule_schedules (rule_id, workspace_id, kind, interval_s) VALUES ($1, $2, 'interval', 300)`, []any{rA, wsA}, 1, ""},
		{"schedule twice", `INSERT INTO rule_schedules (rule_id, workspace_id, kind, interval_s) VALUES ($1, $2, 'interval', 300)`, []any{rA, wsA}, 0, "23505"},
		{"interval below five minutes", `UPDATE rule_schedules SET interval_s = 60`, nil, 0, "23514"},
		{"schedule of a rule of another workspace", `INSERT INTO rule_schedules (rule_id, workspace_id, kind) VALUES ($1, $2, 'cron')`, []any{rB, wsA}, 0, "23503"},
		{"reference", `INSERT INTO rule_references (workspace_id, rule_id, ref_type, ref_id, path) VALUES ($1, $2, 'status', gen_random_uuid(), '/a')`, []any{wsA, rA}, 1, ""},
		{"unknown reference type", `INSERT INTO rule_references (workspace_id, rule_id, ref_type, ref_id, path) VALUES ($1, $2, 'bogus', gen_random_uuid(), '/a')`, []any{wsA, rA}, 0, "23514"},
		{"reference of a rule of another workspace", `INSERT INTO rule_references (workspace_id, rule_id, ref_type, ref_id, path) VALUES ($1, $2, 'status', gen_random_uuid(), '/a')`, []any{wsA, rB}, 0, "23503"},
		{"chain visit", `INSERT INTO rule_chain_visits (chain_id, rule_id, workspace_id, depth) VALUES ($1, $2, $3, 0)`, []any{run, rA, wsA}, 1, ""},
		{"same rule twice in a chain", `INSERT INTO rule_chain_visits (chain_id, rule_id, workspace_id, depth) VALUES ($1, $2, $3, 1)`, []any{run, rA, wsA}, 0, "23505"},
		{"delay", `INSERT INTO rule_delays (id, workspace_id, rule_id, rule_version_no, run_id, run_created_at, step_id, resume_path, subject_type, subject_id, context, chain_id, chain_depth, resume_at) VALUES (` + idExpr + `, $1, $2, 1, $3, now(), 's', '/p', 'issue', gen_random_uuid(), '{}', gen_random_uuid(), 0, now() + interval '1 day')`, []any{wsA, rA, run}, 1, ""},
		{"delay for the same step again", `INSERT INTO rule_delays (id, workspace_id, rule_id, rule_version_no, run_id, run_created_at, step_id, resume_path, subject_type, subject_id, context, chain_id, chain_depth, resume_at) VALUES (` + idExpr + `, $1, $2, 1, $3, now(), 's', '/p', 'issue', gen_random_uuid(), '{}', gen_random_uuid(), 0, now() + interval '1 day')`, []any{wsA, rA, run}, 0, "23505"},
		{"delay over a year", `INSERT INTO rule_delays (id, workspace_id, rule_id, rule_version_no, run_id, run_created_at, step_id, resume_path, subject_type, subject_id, context, chain_id, chain_depth, resume_at) VALUES (` + idExpr + `, $1, $2, 1, gen_random_uuid(), now(), 's', '/p', 'issue', gen_random_uuid(), '{}', gen_random_uuid(), 0, now() + interval '400 days')`, []any{wsA, rA}, 0, "23514"},
		{"unknown delay state", `UPDATE rule_delays SET state = 'bogus'`, nil, 0, "23514"},
		{"account", acct, []any{wsA, u, iA, "x1"}, 1, ""},
		{"account of the user again", acct, []any{wsA, u, iA, "x2"}, 0, "23505"},
		{"external user twice", acct, []any{wsA, idOf(wsA, "u2"), iA, "x1"}, 0, "23505"},
		{"account of an integration of another workspace", acct, []any{wsB, idOf(wsB, "u1"), iA, "x3"}, 0, "42501"},
		{"run in a month partition", insRuleRun, []any{wsA, run, "2026-12-15", "applied", nil}, 1, ""},
		{"run in the default partition", insRuleRun, []any{wsA, uuid.New(), "2031-01-01", "applied", nil}, 1, ""},
		{"unknown run status", insRuleRun, []any{wsA, uuid.New(), "2026-12-15", "bogus", nil}, 0, "23514"},
		{"unknown skip reason", insRuleRun, []any{wsA, uuid.New(), "2026-12-15", "blocked_loop", "bogus"}, 0, "23514"},
		{"run action", `INSERT INTO rule_run_actions (id, created_at, workspace_id, run_id, seq, step_id, action_type, status) VALUES (` + idExpr + `, '2026-12-15', $1, $2, 0, 'a1', 'notify', 'applied')`, []any{wsA, run}, 1, ""},
		{"run action with the same seq", `INSERT INTO rule_run_actions (id, created_at, workspace_id, run_id, seq, step_id, action_type, status) VALUES (` + idExpr + `, '2026-12-15', $1, $2, 0, 'a2', 'notify', 'applied')`, []any{wsA, run}, 0, "23505"},
		{"receipt", `INSERT INTO integration_event_receipts (id, workspace_id, integration_id, provider_delivery_id, event_type, status, payload_sha256) VALUES (` + idExpr + `, $1, $2, 'd1', 'push', 'processed', decode(repeat('ab', 32), 'hex'))`, []any{wsA, iA}, 1, ""},
		{"receipt with a short hash", `INSERT INTO integration_event_receipts (id, workspace_id, integration_id, provider_delivery_id, event_type, status, payload_sha256) VALUES (` + idExpr + `, $1, $2, 'd1', 'push', 'processed', '\x00')`, []any{wsA, iA}, 0, "23514"},
	})
	runTries(t, e, wsB, []cfgTry{{"the other workspace sees no run", `SELECT count(*) FROM rule_runs`, nil, 1, ""}})
}
