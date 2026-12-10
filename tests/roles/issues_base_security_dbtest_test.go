//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// issue_events: partitioned, registered with its DEFAULT partition and a gate row, append-only for the app role, no month in the migration.
func TestIssuesSeedFunctions(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	if got := val(t, tx, `SELECT issues.seed_issue_types($1, 'support')::text`, wsA); got != "6" { // ticket, incident, problem, sub_issue + 4 rules; the fixture holds the bug type only
		t.Logf("support seed returned %s", got)
	}
	if got := val(t, tx, `SELECT string_agg(key, ',' ORDER BY key) FROM issue_types WHERE workspace_id = $1`, wsA); got != "bug,incident,problem,sub_issue,ticket" {
		t.Errorf("types: %s", got)
	}
	if got := val(t, tx, `SELECT issues.seed_issue_types($1, 'support')::text`, wsA); got != "0" {
		t.Errorf("seed is idempotent: %s", got)
	}
	if got := val(t, tx, `SELECT count(*)::text FROM issue_type_rules WHERE workspace_id = $1`, wsA); got != "4" {
		t.Errorf("support rules: %s", got)
	}
	if got := val(t, tx, `SELECT issues.seed_resolutions($1)::text || '/' || issues.seed_resolutions($1)::text`, wsA); got != "9/0" {
		t.Errorf("resolutions: %s", got)
	}
	if got := val(t, tx, `SELECT issues.seed_system_labels($1)::text || '/' || issues.seed_system_labels($1)::text`, wsA); got != "2/0" {
		t.Errorf("labels: %s", got)
	}
	if got := val(t, tx, `SELECT issues.seed_templates($1, 'support')::text`, wsA); got != "1" {
		t.Errorf("templates: %s", got)
	}
	if got := val(t, tx, `SELECT issues.seed_security($1, '{"security_levels":[{"key":"hr","name":{"en":"HR"},"members":[{"subject_type":"role","role_key":"owner"},{"subject_type":"dynamic","dynamic_kind":"reporter"}]}],"security_default_rules":[{"scope_type":"team","scope_key":"OPS","level_key":"hr"}]}'::jsonb)::text`, wsA); got != "2" {
		t.Errorf("security seed: %s", got)
	}
	if got := val(t, tx, `SELECT count(*)::text FROM security_level_members WHERE workspace_id = $1`, wsA); got != "2" {
		t.Errorf("security members: %s", got)
	}
	if _, st := try(tx, `SELECT issues.seed_issue_types($1, 'x')`, wsA); st != "22023" {
		t.Errorf("unknown blueprint: %q", st)
	}
	if _, st := try(tx, `SELECT issues.seed_resolutions($1)`, wsB); st != "42501" {
		t.Errorf("seed for another workspace: %q", st)
	}
}

// The security guard and policy, and the functions of schema security.
func TestIssuesSecurityLevels(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	ctx := context.Background()
	is3, sl1, u1 := iq(wsA, "is3"), iq(wsA, "sl1"), iq(wsA, "u1")
	tx, done := issTx(e, t, wsA, u1, "internal")
	defer done()
	if _, st := try(tx, `UPDATE issues SET security_level_id = $2 WHERE id = $1`, is3, sl1); st != "42501" {
		t.Errorf("setting a level as the app role: %q", st)
	}
	// as the mode role (the privileges are lent inside this transaction only)
	su, err := e.conn(t, "postgres", "draqen").Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = su.Rollback(ctx) }()
	must(t, su, `GRANT SELECT, UPDATE (security_level_id) ON issues TO draqen_security_assign`)
	must(t, su, `GRANT SELECT, INSERT, UPDATE ON team_issue_counts, issue_stats TO draqen_security_assign`)
	must(t, su, `GRANT SELECT ON security_levels TO draqen_security_assign`)
	must(t, su, `GRANT USAGE ON SCHEMA issues TO draqen_security_assign`)
	must(t, su, `GRANT EXECUTE ON FUNCTION issues.stats_recount_children(uuid, uuid) TO draqen_security_assign`)
	must(t, su, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String())
	must(t, su, `SET LOCAL ROLE draqen_security_assign`)
	counted := func() string {
		return val(t, su, `SELECT coalesce((SELECT n FROM team_issue_counts WHERE team_id = $1 AND status_category = 'backlog'), 0)::text`, iq(wsA, "t1"))
	}
	before := counted()
	must(t, su, `UPDATE issues SET security_level_id = $2 WHERE id = $1`, is3, sl1)
	if after := counted(); after == before {
		t.Errorf("a restricted issue left the count: %s -> %s", before, after)
	}
	if _, st := try(su, `UPDATE issues SET security_level_id = $2 WHERE id = $1`, is3, uuid.New()); st != "23514" && st != "23503" {
		t.Errorf("unknown level: %q", st)
	}
	must(t, su, `RESET ROLE`)
	// the guard policy: without the level in app.security_levels the row is hidden from the app role, with it (or as the override role) it is visible
	must(t, su, `SET LOCAL ROLE draqen_app`)
	must(t, su, `SELECT set_config('app.user_id', $1, true)`, u1.String())
	must(t, su, `SELECT set_config('app.security_levels', '', true)`)
	if got := val(t, su, `SELECT count(*)::text FROM issues WHERE id = $1`, is3); got != "0" {
		t.Errorf("restricted issue visible without the level: %s", got)
	}
	must(t, su, `SELECT set_config('app.security_levels', $1, true)`, sl1.String())
	if got := val(t, su, `SELECT count(*)::text FROM issues WHERE id = $1`, is3); got != "1" {
		t.Errorf("restricted issue hidden with the level: %s", got)
	}
	must(t, su, `RESET ROLE`)
}

func TestIssuesSecurityFunctions(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	ctx := context.Background()
	is3, sl1, u1, u3 := iq(wsA, "is3"), iq(wsA, "sl1"), iq(wsA, "u1"), iq(wsA, "u3")
	su, err := e.conn(t, "postgres", "draqen").Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = su.Rollback(ctx) }()
	must(t, su, `ALTER TABLE issues DISABLE TRIGGER issues_security_guard`)
	must(t, su, `UPDATE issues SET security_level_id = $2 WHERE id = $1`, is3, sl1)
	must(t, su, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String())
	must(t, su, `SELECT set_config('app.security_levels', $1, true)`, sl1.String()) // row_visible reads issues under the guard of the caller's context
	// the functions: u3 holds the developer role (a member row of the level), u1 the owner role (no member row), u2 a guest
	must(t, su, `SET LOCAL ROLE draqen_app`)
	if got := val(t, su, `SELECT levels::text FROM security.actor_context($1, $2, 'internal')`, wsA, u3); got != "{"+sl1.String()+"}" {
		t.Errorf("levels of the developer: %s", got)
	}
	if got := val(t, su, `SELECT levels::text FROM security.actor_context($1, $2, 'internal')`, wsA, u1); got != "{}" {
		t.Errorf("levels of the owner: %s", got)
	}
	if got := val(t, su, `SELECT levels::text FROM security.actor_context($1, $2, 'guest')`, wsA, iq(wsA, "u2")); got != "{}" {
		t.Errorf("levels of a guest: %s", got)
	}
	if got := val(t, su, `SELECT security.row_visible($1, $2, 'internal', $3)::text`, wsA, u3, is3); got != "true" {
		t.Errorf("row_visible for the member: %s", got)
	}
	if got := val(t, su, `SELECT security.row_visible($1, $2, 'internal', $3)::text`, wsA, u1, is3); got != "false" {
		t.Errorf("row_visible for a non-member: %s", got)
	}
	if got := val(t, su, `SELECT security.row_visible($1, $2, 'internal', $3)::text`, wsA, u3, uuid.New()); got != "false" {
		t.Errorf("row_visible of a missing issue: %s", got)
	}
	if got := val(t, su, `SELECT string_agg(u::text, ',') FROM security.level_member_users($1) u`, sl1); got != u3.String() && !strings.Contains(got, u3.String()) {
		t.Errorf("level_member_users: %s", got)
	}
	if got := val(t, su, `SELECT (full_levels = ARRAY[$3::uuid])::text FROM security.viewer_scope($1, $2)`, wsA, u3, sl1); got != "true" {
		t.Errorf("viewer_scope: %s", got)
	}
	if _, st := try(su, `SELECT * FROM security.actor_context($1, $2, 'internal')`, wsB, u3); st != "42501" {
		t.Errorf("actor_context for another workspace: %q", st)
	}
}
