//go:build dbtest

package authzcache_test

import (
	"context"
	"strings"
	"testing"
)

func replaceWS(sql, ws string) string { return strings.ReplaceAll(sql, ":WS:", ws) }

const teamSeedSQL = `SELECT set_config('app.workspace_id', ':WS:', false);
INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (md5(':WS:' || 't1')::uuid, ':WS:', 'TEAMA', 'Team A', 'a')`

func TestTeamSoftDeleteAndRestoreBumpTheRolesEpoch(t *testing.T) {
	r := newRig(t, nil)
	r.d.OwnerExec(t, replaceWS(teamSeedSQL, wsA.String()))
	e0 := r.workspace(t, wsA).RolesEpoch
	r.write(t, wsA, `UPDATE teams SET deleted_at = now() WHERE workspace_id = $1 AND id = md5($1::text || 't1')::uuid`)
	e1 := r.workspace(t, wsA).RolesEpoch
	if e1 <= e0 {
		t.Errorf("soft delete: epoch %d -> %d, want a raise", e0, e1)
	}
	r.write(t, wsA, `UPDATE teams SET deleted_at = NULL WHERE workspace_id = $1 AND id = md5($1::text || 't1')::uuid`)
	if e2 := r.workspace(t, wsA).RolesEpoch; e2 <= e1 {
		t.Errorf("restore: epoch %d -> %d, want a raise", e1, e2)
	}
}

func TestOwnerMissingCountsOnlyUnexpiredMembers(t *testing.T) {
	cases := []struct {
		name    string
		sql     string
		missing bool
	}{
		{"unexpired owner member", ``, false},
		{"owner member with a future expiry", `UPDATE workspace_members SET expires_at = now() + interval '1 hour' WHERE user_id = md5(':WS:' || 'own')::uuid`, false},
		{"expired direct owner", `UPDATE workspace_members SET expires_at = now() - interval '1 hour' WHERE user_id = md5(':WS:' || 'own')::uuid`, true},
		{"expired member with a live owner assignment", `UPDATE workspace_members SET role_id = md5(':WS:' || 'r_dev')::uuid WHERE user_id = md5(':WS:' || 'own')::uuid;
INSERT INTO role_assignments (id, workspace_id, subject_type, user_id, subject_member_type, role_id) VALUES (md5(':WS:' || 'a_own')::uuid, ':WS:', 'user', md5(':WS:' || 'own')::uuid, 'internal', md5(':WS:' || 'r_owner')::uuid);
UPDATE workspace_members SET expires_at = now() - interval '1 hour' WHERE user_id = md5(':WS:' || 'own')::uuid`, true},
		{"unexpired member with a live owner assignment", `UPDATE workspace_members SET role_id = md5(':WS:' || 'r_dev')::uuid WHERE user_id = md5(':WS:' || 'own')::uuid;
INSERT INTO role_assignments (id, workspace_id, subject_type, user_id, subject_member_type, role_id) VALUES (md5(':WS:' || 'a_own')::uuid, ':WS:', 'user', md5(':WS:' || 'own')::uuid, 'internal', md5(':WS:' || 'r_owner')::uuid)`, false},
		{"suspended owner", `UPDATE workspace_members SET status = 'suspended' WHERE user_id = md5(':WS:' || 'own')::uuid`, true},
	}
	r := newRig(t, nil)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cn := r.d.OwnerConn(t)
			ctx := context.Background()
			tx, err := cn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err := tx.Exec(ctx, replaceWS(`SELECT set_config('app.workspace_id', ':WS:', true)`, wsA.String())); err != nil {
				t.Fatal(err)
			}
			if c.sql != "" {
				if _, err := tx.Exec(ctx, replaceWS(c.sql, wsA.String())); err != nil {
					t.Fatal(err)
				}
			}
			var got bool
			if err := tx.QueryRow(ctx, `SELECT identity.owner_missing($1)`, wsA).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != c.missing {
				t.Errorf("owner_missing = %v, want %v", got, c.missing)
			}
		})
	}
}
