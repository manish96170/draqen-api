//go:build dbtest

package roles

import (
	"testing"

	"github.com/google/uuid"
)

// issue_events: partitioned, registered with its DEFAULT partition and a gate row, append-only for the app role, no month in the migration.
func TestIssuesMutationsAndIdempotence(t *testing.T) {
	e := setup(t)
	if n := e.migrateUp(t); n != 0 {
		t.Errorf("the second run applied %d files", n)
	}
	if got := column(t, e, `SELECT phase || ':' || count(*) FROM platform.schema_migrations WHERE module = 'issues' GROUP BY phase`); len(got) != 1 || got[0] != "expand:15" {
		t.Errorf("issues migrations: %v", got)
	}
	for _, m := range []struct {
		name, brk string
		check     func(testing.TB, *env) []string
	}{
		{"RLS not forced", `ALTER TABLE comments NO FORCE ROW LEVEL SECURITY`, issuesRLSProblems},
		{"guard policy dropped", `DROP POLICY security_level_guard ON issues`, issuesRLSProblems},
		{"foreign key removed", `ALTER TABLE issue_labels DROP CONSTRAINT fk_issue_labels_issue_id`, issuesKeyProblems},
		{"index removed", `DROP INDEX ix_issues_ws_sync`, issuesIndexProblems},
		{"column dropped", `ALTER TABLE issue_stats DROP COLUMN time_spent_s`, issuesColumnProblems},
		{"grant added", `GRANT SELECT ON issue_stats TO draqen_worker`, issuesGrantProblems},
	} {
		e = setup(t)
		if p := m.check(t, e); len(p) != 0 {
			t.Fatalf("%s: dirty before the mutation: %v", m.name, p)
		}
		if _, err := e.conn(t, "postgres", "draqen").Exec(bg(), m.brk); err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
		if len(m.check(t, e)) == 0 {
			t.Errorf("mutation %q was not caught", m.name)
		}
	}
	// a removed trigger is caught by the behaviour: without issues_counts_ins an insert leaves the count alone
	e = setup(t)
	e.issuesFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(bg(), `DROP TRIGGER issues_counts_ins ON issues`); err != nil {
		t.Fatal(err)
	}
	var before, after int
	_ = su.QueryRow(bg(), `SELECT coalesce(sum(n), 0) FROM team_issue_counts`).Scan(&before)
	if _, err := su.Exec(bg(), `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key) VALUES (gen_random_uuid(), $1, $2, 500, $3, 't', $4, 'backlog', 'k')`,
		wsA, iq(wsA, "t1"), iq(wsA, "it1"), iq(wsA, "st1")); err != nil {
		t.Fatal(err)
	}
	_ = su.QueryRow(bg(), `SELECT coalesce(sum(n), 0) FROM team_issue_counts`).Scan(&after)
	if before != after {
		t.Errorf("the count changed without its trigger: %d -> %d", before, after)
	}
}

// Dropping issues_counts_del (or the update trigger) is caught: after an insert and a delete the counters must be back where they were.
func TestIssuesCountsTriggerMutationsAreCaught(t *testing.T) {
	for _, drop := range []string{"", "DROP TRIGGER issues_counts_del ON issues", "DROP TRIGGER issues_counts_upd ON issues"} {
		e := setup(t)
		e.issuesFixtureRows(t)
		su := e.conn(t, "postgres", "draqen")
		if drop != "" {
			if _, err := su.Exec(bg(), drop); err != nil {
				t.Fatal(err)
			}
		}
		sum := func() int {
			var n int
			if err := su.QueryRow(bg(), `SELECT coalesce(sum(n), 0)::int FROM team_issue_counts`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		before := sum()
		id := uuid.New()
		if _, err := su.Exec(bg(), `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key) VALUES ($1, $2, $3, 600, $4, 't', $5, 'backlog', 'k')`,
			id, wsA, iq(wsA, "t1"), iq(wsA, "it1"), iq(wsA, "st1")); err != nil {
			t.Fatal(err)
		}
		if _, err := su.Exec(bg(), `UPDATE issues SET status_category = 'started' WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		var started int
		_ = su.QueryRow(bg(), `SELECT coalesce(sum(n), 0)::int FROM team_issue_counts WHERE status_category = 'started'`).Scan(&started)
		upd := started == 3 // the fixture holds one started issue in each of the two workspaces; the update moved this one from backlog to started
		if _, err := su.Exec(bg(), `DELETE FROM issues WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		after := sum()
		if ok := upd && after == before; (drop == "") != ok {
			t.Errorf("%q: counters %d -> %d after insert, update (started %d) and delete", drop, before, after, started)
		}
	}
}
