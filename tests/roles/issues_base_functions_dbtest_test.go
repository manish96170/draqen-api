//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// issue_events: partitioned, registered with its DEFAULT partition and a gate row, append-only for the app role, no month in the migration.
func TestIssuesEventsPartitionAndAppendOnly(t *testing.T) {
	e := setup(t)
	if got := column(t, e, `SELECT partition_name || '|' || class || '|' || range_from::text || '|' || range_to::text FROM partition_registry WHERE parent_table = 'issue_events'`); len(got) != 1 || got[0] != "issue_events_default|L|-infinity|infinity" {
		t.Errorf("registry: %v", got)
	}
	if got := column(t, e, `SELECT parent_table || '|' || state FROM partition_gate WHERE parent_table = 'issue_events'`); len(got) != 1 || got[0] != "issue_events|open" {
		t.Errorf("gate: %v", got)
	}
	if got := column(t, e, `SELECT c.relname FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid WHERE i.inhparent = 'issue_events'::regclass`); strings.Join(got, ",") != "issue_events_default" {
		t.Errorf("partitions: %v", got)
	}
	if got := column(t, e, `SELECT partstrat FROM pg_partitioned_table WHERE partrelid = 'issue_events'::regclass`); got[0] != "r" {
		t.Errorf("partition strategy: %v", got)
	}
	if got := column(t, e, `SELECT count(*)::text FROM pg_trigger WHERE tgrelid = 'issue_events_default'::regclass AND NOT tgisinternal AND tgname IN ('partition_default_count', 'partition_default_truncate')`); got[0] != "2" {
		t.Errorf("default partition guard triggers: %v", got)
	}
	e.issuesFixtureRows(t) // four events land in the DEFAULT partition: the gate counts them
	if got := column(t, e, `SELECT state || '|' || default_rows FROM partition_gate WHERE parent_table = 'issue_events'`); got[0] != "block|4" {
		t.Errorf("gate after rows in the default partition: %v", got)
	}
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	ev := func() uuid.UUID {
		id := uuid.New()
		must(t, tx, `INSERT INTO issue_events (id, workspace_id, issue_id, type, actor_type, change_group_id, sync_id) VALUES ($1, $2, $3, 'issue.updated', 'system', $4, 7)`, id, wsA, iq(wsA, "is1"), uuid.New())
		return id
	}
	id := ev()
	for _, q := range []string{`UPDATE issue_events SET type = 'x' WHERE id = $1`, `DELETE FROM issue_events WHERE id = $1`} {
		if _, st := try(tx, q, id); st != "42501" {
			t.Errorf("%s: state %q, want 42501", q, st)
		}
	}
	if _, st := try(tx, `INSERT INTO issue_events (id, workspace_id, issue_id, type, actor_type, change_group_id) VALUES (gen_random_uuid(), $1, $2, 'x', 'system', gen_random_uuid())`, wsA, iq(wsA, "is1")); st != "23502" {
		t.Errorf("an event without sync_id: %q", st)
	}
	if _, st := try(tx, `INSERT INTO issue_events (id, workspace_id, issue_id, type, actor_type, change_group_id, sync_id, chain_depth) VALUES (gen_random_uuid(), $1, $2, 'x', 'system', gen_random_uuid(), 1, 21)`, wsA, iq(wsA, "is1")); st != "23514" {
		t.Errorf("chain depth 21: %q", st)
	}
	// the DEFAULT partition cannot be read or written directly by the app role beyond the parent's grants, and has no policy of its own
	if _, st := try(tx, `DELETE FROM issue_events_default`); st != "42501" {
		t.Errorf("direct delete on the default partition: %q", st)
	}
}

// issues.reassign_user: rewrites the references of one workspace, merges the key collisions, refuses another workspace and bad arguments, leaves workspace B alone.
func TestIssuesReassignUser(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	ctx := context.Background()
	u1, u3 := iq(wsA, "u1"), iq(wsA, "u3")
	tx, done := issTx(e, t, wsA, u1, "internal")
	defer done()
	if _, st := try(tx, `SELECT issues.reassign_user($1, $2, $3)`, wsB, iq(wsB, "u1"), iq(wsB, "u3")); st != "42501" {
		t.Errorf("another workspace: %q", st)
	}
	if _, st := try(tx, `SELECT issues.reassign_user($1, $2, $2)`, wsA, u1); st != "22023" {
		t.Errorf("same user: %q", st)
	}
	// u3 is a primary assignee of is1 already; u1 gets added so the merge keeps one row and the primary flag moves
	must(t, tx, `INSERT INTO issue_assignees (workspace_id, issue_id, user_id) VALUES ($1, $2, $3)`, wsA, iq(wsA, "is1"), u1)
	res := val(t, tx, `SELECT issues.reassign_user($1, $2, $3)::text`, wsA, u1, u3)
	if !strings.Contains(res, `"done": true`) {
		t.Fatalf("result %s", res)
	}
	var left int
	for _, q := range []string{`SELECT count(*) FROM issues WHERE created_by_id = $1 OR reporter_id = $1`, `SELECT count(*) FROM comments WHERE author_id = $1`, `SELECT count(*) FROM issue_subscribers WHERE user_id = $1`,
		`SELECT count(*) FROM components WHERE lead_id = $1`, `SELECT count(*) FROM reactions WHERE user_id = $1`, `SELECT count(*) FROM issue_drafts WHERE user_id = $1`, `SELECT count(*) FROM security_levels WHERE created_by_id = $1`,
		`SELECT count(*) FROM security_level_owners WHERE user_id = $1 OR created_by_id = $1`, `SELECT count(*) FROM files WHERE uploaded_by_id = $1`, `SELECT count(*) FROM issue_assignees WHERE user_id = $1`} {
		if err := tx.QueryRow(ctx, q, u1).Scan(&left); err != nil || left != 0 {
			t.Errorf("%s: %d rows of the source user left (%v)", q, left, err)
		}
	}
	if got := val(t, tx, `SELECT count(*)::text || '/' || count(*) FILTER (WHERE is_primary) FROM issue_assignees WHERE issue_id = $1`, iq(wsA, "is1")); got != "1/1" {
		t.Errorf("assignee merge: %s", got)
	}
	if got := val(t, tx, `SELECT (assignee_id = $2)::text FROM issues WHERE id = $1`, iq(wsA, "is1"), u3); got != "true" {
		t.Errorf("assignee mirror: %s", got)
	}
	// the other workspace is untouched (read as the superuser)
	var n int
	if err := e.conn(t, "postgres", "draqen").QueryRow(ctx, `SELECT count(*) FROM issues WHERE workspace_id = $1 AND created_by_id = $2`, wsB, iq(wsB, "u1")).Scan(&n); err != nil || n == 0 {
		t.Errorf("workspace B rows were rewritten: %d (%v)", n, err)
	}
	// customs: a user field and a multiuser field are rewritten
	must(t, tx, `UPDATE issues SET custom = jsonb_build_object('f1', $2::text, 'f2', jsonb_build_array($2::text, 'other'), 'f3', 'keep') WHERE id = $1`, iq(wsA, "is3"), u1.String())
	must(t, tx, `SELECT issues.reassign_user($1, $2, $3)`, wsA, u1, u3)
	if got := val(t, tx, `SELECT custom::text FROM issues WHERE id = $1`, iq(wsA, "is3")); !strings.Contains(got, u3.String()) || strings.Contains(got, u1.String()) || !strings.Contains(got, "keep") {
		t.Errorf("custom after reassign: %s", got)
	}
}

// The preconditions of issues.reassign_user (01 11.1): two different users, both members of the context workspace with the same member type, an active target; the source may be
// a member that is not active. Every refusal is 22023 and changes nothing; the success path rewrites the rows.
func TestIssuesReassignUserPreconditions(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	u1, u2, u3 := iq(wsA, "u1"), iq(wsA, "u2"), iq(wsA, "u3")
	tx, done := issTx(e, t, wsA, u1, "internal")
	defer done()
	call := `SELECT issues.reassign_user($1, $2, $3)`
	for _, c := range []struct {
		name     string
		from, to uuid.UUID
	}{
		{"the same user", u1, u1},
		{"a source that is not a member", uuid.New(), u3},
		{"a target that is not a member", u1, uuid.New()},
		{"member types that differ (internal to guest)", u1, u2},
		{"member types that differ (guest to internal)", u2, u3},
		{"a member of another workspace", iq(wsB, "u1"), u3},
	} {
		if _, st := try(tx, call, wsA, c.from, c.to); st != "22023" {
			t.Errorf("%s: state %q, want 22023", c.name, st)
		}
	}
	if _, st := try(tx, `SELECT issues.reassign_user($1, $2, $3, 0)`, wsA, u1, u3); st != "22023" {
		t.Errorf("batch 0: state %q", st)
	}
	if got := val(t, tx, `SELECT count(*)::text FROM issues WHERE created_by_id = $1`, u1); got == "0" {
		t.Errorf("a refused call changed rows")
	}
	if n, st := try(tx, call, wsA, u1, u3); n != 1 || st != "" {
		t.Errorf("two active internal members: %d %q", n, st)
	}
	// a source that is not active (a removed or placeholder member) is allowed, a target that is not active is not
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(bg(), `UPDATE workspace_members SET status = 'suspended' WHERE workspace_id = $1 AND user_id = $2`, wsA, u3); err != nil {
		t.Fatal(err)
	}
	tx2, done2 := issTx(e, t, wsA, u1, "internal")
	defer done2()
	if _, st := try(tx2, call, wsA, u1, u3); st != "22023" {
		t.Errorf("a suspended target: %q", st)
	}
	if n, st := try(tx2, call, wsA, u3, u1); n != 1 || st != "" {
		t.Errorf("a suspended source: %d %q", n, st)
	}
}
