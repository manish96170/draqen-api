//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// F02-48: the last active owner, the team tree and the team keys.
func TestIdentityOwnerAndTeamRules(t *testing.T) {
	e := setup(t)
	e.seedIdentity(t)
	tx, done := suTx(e, t)
	defer done()
	ctx := context.Background()
	if _, err := tx.Exec(ctx, `SET CONSTRAINTS ALL IMMEDIATE`); err != nil {
		t.Fatal(err)
	}
	expectStates(t, tx, []idCase{
		ic("the last owner is not removed", "23514", `DELETE FROM workspace_members WHERE workspace_id = $1 AND user_id = $2`, wsB, uOwnB),
		ic("the last owner is not demoted", "23514", `UPDATE workspace_members SET role_id = $1 WHERE user_id = $2`, rDevA, uOwnA),
		ic("the last owner is not suspended", "23514", `UPDATE workspace_members SET status = 'suspended' WHERE user_id = $1`, uOwnA),
		ic("a second owner first", "", `UPDATE workspace_members SET role_id = $1 WHERE user_id = $2`, rOwnA, uDevA),
	})
	if _, err := tx.Exec(ctx, `UPDATE workspaces SET status = 'pending_deletion' WHERE id = $1`, wsB); err != nil {
		t.Fatal(err)
	}
	expectStates(t, tx, []idCase{ic("a workspace in deletion may lose its owner", "", `DELETE FROM workspace_members WHERE workspace_id = $1 AND user_id = $2`, wsB, uOwnB)})
	org := uuid.New()
	if _, err := tx.Exec(ctx, `INSERT INTO organizations (id, slug, name) VALUES ($1, 'org-t', 'Org')`, org); err != nil {
		t.Fatal(err)
	}
	ids := make([]uuid.UUID, 6)
	for i := range ids {
		ids[i] = uuid.New()
		var parent any
		if i > 0 {
			parent = ids[i-1]
		}
		if _, err := tx.Exec(ctx, `INSERT INTO teams (id, workspace_id, key, name, sort_key, parent_team_id, is_private) VALUES ($1, $2, $3, 'T', 'a', $4, $5)`, ids[i], wsA, "T"+string(rune('A'+i)), parent, i >= 1); err != nil {
			t.Fatalf("tree level %d: %v", i, err)
		}
	}
	const insTeam = `INSERT INTO teams (id, workspace_id, key, name, sort_key, parent_team_id, is_private) VALUES (gen_random_uuid(), $1, $2, 'T', 'a', $3, $4)`
	expectStates(t, tx, []idCase{
		ic("lower case key", "23514", insTeam, wsA, "abc", nil, false),
		ic("duplicate key", "23505", insTeam, wsA, "TA", nil, false),
		ic("a seventh level", "23514", insTeam, wsA, "TG", ids[5], true),
		ic("a child of a private team is private", "23514", `INSERT INTO teams (id, workspace_id, key, name, sort_key, parent_team_id, is_private) VALUES (gen_random_uuid(), $1, 'TH', 'T', 'a', $2, false)`, wsA, ids[1]),
		ic("cycle", "23514", `UPDATE teams SET parent_team_id = $1 WHERE id = $2`, ids[3], ids[0]),
		ic("own parent", "23514", `UPDATE teams SET parent_team_id = id WHERE id = $1`, ids[0]),
		ic("organisation needs cross company mode", "23514", `UPDATE teams SET organization_id = $2 WHERE id = $1`, ids[0], org),
	})
	team := ids[0]
	expectStates(t, tx, []idCase{
		ic("internal member joins", "", `INSERT INTO team_members (workspace_id, team_id, user_id) VALUES ($1, $2, $3)`, wsA, team, uDevA),
		ic("a customer never joins a team", "23514", `INSERT INTO team_members (workspace_id, team_id, user_id) VALUES ($1, $2, $3)`, wsA, team, uCusA),
		ic("a non member never joins a team", "23503", `INSERT INTO team_members (workspace_id, team_id, user_id) VALUES ($1, $2, $3)`, wsA, team, uOwnB),
	})
}

// F02-48: retired team keys become aliases, a purged team leaves its keys reserved.
func TestIdentityTeamKeyAliases(t *testing.T) {
	e := setup(t)
	e.seedIdentity(t)
	ctx := context.Background()
	tx2, done2 := suTx(e, t)
	defer done2()
	one := uuid.New()
	if _, err := tx2.Exec(ctx, `INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES ($1, $2, 'ENG', 'E', 'a')`, one, wsA); err != nil {
		t.Fatal(err)
	}
	if _, err := tx2.Exec(ctx, `UPDATE teams SET key = 'ENX' WHERE id = $1`, one); err != nil {
		t.Fatal(err)
	}
	if n := countIn(t, tx2, `SELECT count(*) FROM team_key_aliases WHERE team_id = $1 AND key = 'ENG'`, one); n != 1 {
		t.Errorf("the old key is retired into an alias: %d rows", n)
	}
	expectStates(t, tx2, []idCase{
		ic("another team cannot take a retired key", "23505", `INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (gen_random_uuid(), $1, 'ENG', 'E2', 'a')`, wsA),
		ic("an alias cannot equal a live key", "23505", `INSERT INTO team_key_aliases (id, workspace_id, team_id, key) VALUES (gen_random_uuid(), $1, $2, 'ENX')`, wsA, seedTeam),
	})
	if _, err := tx2.Exec(ctx, `UPDATE teams SET key = 'ENG' WHERE id = $1`, one); err != nil {
		t.Fatalf("re-taking the own alias: %v", err)
	}
	if n := countIn(t, tx2, `SELECT count(*) FROM team_key_aliases WHERE team_id = $1`, one); n != 1 {
		t.Errorf("after re-taking ENG only ENX stays an alias: %d rows", n)
	}
	if _, err := tx2.Exec(ctx, `DELETE FROM teams WHERE id = $1`, one); err != nil {
		t.Fatal(err)
	}
	if n := countIn(t, tx2, `SELECT count(*) FROM team_key_aliases WHERE reserved_only AND team_id IS NULL AND workspace_id = $1`, wsA); n != 2 {
		t.Errorf("a purged team leaves both keys reserved: %d", n)
	}
}
