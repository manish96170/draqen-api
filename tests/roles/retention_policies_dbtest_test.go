//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

const insPolicy = `INSERT INTO retention_policies (id, workspace_id, target, team_id, retention_days, action) VALUES (` + idExpr + `, $1, $2, $3, $4, $5)`

// F00-U110: retention_policies as the app role writes them: only configurable classes, value bounds, team and action rules.
func TestRetentionPolicyConstraints(t *testing.T) {
	e := setup(t)
	tm := uuid.New()
	e.seedTeam(t, wsA, tm)
	runSeq(t, e, wsA, []cfgTry{
		{"fixed class rule_runs", insPolicy, []any{wsA, "rule_runs", nil, 90, "purge"}, 0, "23503"},
		{"fixed class audit_payloads", insPolicy, []any{wsA, "audit_payloads", nil, 90, "purge"}, 0, "23503"},
		{"fixed class with a forged flag", `INSERT INTO retention_policies (id, workspace_id, target, target_configurable, retention_days) VALUES (` + idExpr + `, $1, 'rule_runs', false, 90)`, []any{wsA}, 0, "23514"},
		{"setting-backed deleted_items", insPolicy, []any{wsA, "deleted_items", nil, 30, "purge"}, 0, "23514"},
		{"setting-backed notifications_read", insPolicy, []any{wsA, "notifications_read", nil, 60, "purge"}, 0, "23514"},
		{"setting-backed email_raw", insPolicy, []any{wsA, "email_raw", nil, 180, "purge"}, 0, "23514"},
		{"unknown target", insPolicy, []any{wsA, "nope", nil, 1, "purge"}, 0, "23503"},
		{"audit_log below min", insPolicy, []any{wsA, "audit_log", nil, 29, "purge"}, 0, "23514"},
		{"audit_log above max", insPolicy, []any{wsA, "audit_log", nil, 2556, "purge"}, 0, "23514"},
		{"audit_log at min", insPolicy, []any{wsA, "audit_log", nil, 30, "purge"}, 1, ""},
		{"second audit_log row", insPolicy, []any{wsA, "audit_log", nil, 31, "purge"}, 0, "23505"},
		{"update inside bounds", `UPDATE retention_policies SET retention_days = 400 WHERE target = 'audit_log'`, nil, 1, ""},
		{"update above max", `UPDATE retention_policies SET retention_days = 2556 WHERE target = 'audit_log'`, nil, 0, "23514"},
		{"update of the target", `UPDATE retention_policies SET target = 'issue_events.detach'`, nil, 0, "42501"},
		{"negative days", insPolicy, []any{wsA, "audit_log", nil, -1, "purge"}, 0, "23514"},
		{"keep forever (null)", insPolicy, []any{wsA, "issue_events.detach", nil, nil, "purge"}, 1, ""},
		{"access reviews below min", insPolicy, []any{wsA, "identity.access_reviews", nil, 729, "purge"}, 0, "23514"},
		{"access reviews at max", insPolicy, []any{wsA, "identity.access_reviews", nil, 2555, "purge"}, 1, ""},
		{"team on audit_log", insPolicy, []any{wsA, "audit_log", tm, 90, "purge"}, 0, "23514"},
		{"team on closed_issue_archive", insPolicy, []any{wsA, "closed_issue_archive", tm, 90, "archive"}, 1, ""},
		{"workspace row of closed_issue_archive", insPolicy, []any{wsA, "closed_issue_archive", nil, 90, "archive"}, 1, ""},
		{"repeated team row", insPolicy, []any{wsA, "closed_issue_archive", tm, 91, "archive"}, 0, "23505"},
		{"archive action on a non-archive target", insPolicy, []any{wsA, "issue_events.detach", nil, 90, "archive"}, 0, "23514"},
		{"bad action", insPolicy, []any{wsA, "issue_events.detach", nil, 90, "keep"}, 0, "23514"},
		{"row of another workspace", insPolicy, []any{wsB, "audit_log", nil, 90, "purge"}, 0, "42501"},
		{"delete restores the default", `DELETE FROM retention_policies WHERE target = 'audit_log'`, nil, 1, ""},
	})
}

// Policies of two workspaces never meet: the app role sees and changes only its own; the system role reads both and writes none.
func TestRetentionPolicyIsolation(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	for _, ws := range []uuid.UUID{wsA, wsB} {
		if _, err := su.Exec(context.Background(), `INSERT INTO retention_policies (id, workspace_id, target, retention_days) VALUES (`+idExpr+`, $1, 'audit_log', 100)`, ws); err != nil {
			t.Fatal(err)
		}
	}
	count := func(role, state string) int {
		tx, done := inRole(e, t, role, state)
		defer done()
		var n int
		if err := tx.QueryRow(context.Background(), `SELECT count(*) FROM retention_policies`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, c := range []struct {
		role, state string
		want        int
	}{{"draqen_app", wsA.String(), 1}, {"draqen_app", wsB.String(), 1}, {"draqen_app", "empty", 0}, {"draqen_system", "", 2}} {
		if n := count(c.role, c.state); n != c.want {
			t.Errorf("%s %q sees %d, want %d", c.role, c.state, n, c.want)
		}
	}
	tx, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	if n, st := try(tx, `UPDATE retention_policies SET retention_days = 50`); n != 1 || st != "" {
		t.Errorf("own update: %d %s", n, st)
	}
	if n, st := try(tx, `DELETE FROM retention_policies`); n != 1 || st != "" {
		t.Errorf("own delete reached %d rows (%s)", n, st)
	}
	sys, done2 := inRole(e, t, "draqen_system", "")
	defer done2()
	for _, q := range []string{`UPDATE retention_policies SET retention_days = 1`, `DELETE FROM retention_policies`, `INSERT INTO retention_policies (id, workspace_id, target) VALUES (gen_random_uuid(), gen_random_uuid(), 'audit_log')`} {
		if _, st := try(sys, q); st != "42501" {
			t.Errorf("system %q: %s", q, st)
		}
	}
}
