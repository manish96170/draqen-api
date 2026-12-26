//go:build dbtest

package authzcache_test

import (
	"context"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// the seed has one owner member (own); admin and the rest are not owners.
const (
	ownerWhere   = ` WHERE workspace_id = $1 AND user_id = md5($1::text || 'own')::uuid`
	soleOwnerErr = "at least one active owner"
)

// commit runs stmts in a committing tenant transaction as the owner member and returns the commit error (the guard is a deferred trigger).
func (r *rig) commit(stmts ...string) error {
	return r.dbh.WithTx(actorCtx(wsA, idOf(wsA, "own"), "internal"), db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		for _, s := range stmts {
			if _, err := tx.Exec(ctx, s, wsA); err != nil {
				return err
			}
		}
		return nil
	})
}

func TestHarmlessUpdateOfAnExpiredSoleOwnerCommits(t *testing.T) {
	r := newRig(t, nil)
	w := "'" + wsA.String() + "'::uuid"
	r.d.OwnerExec(t, `ALTER TABLE workspace_members DISABLE TRIGGER trg_ensure_owner_exists`)
	r.d.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+wsA.String()+`', false); UPDATE workspace_members SET expires_at = now() - interval '1 hour'`+strings.ReplaceAll(ownerWhere, "$1", w))
	r.d.OwnerExec(t, `ALTER TABLE workspace_members ENABLE TRIGGER trg_ensure_owner_exists`)
	if err := r.commit(`UPDATE workspace_members SET last_active_at = now(), title = 'x'` + ownerWhere); err != nil {
		t.Errorf("update of an already expired owner: %v", err)
	}
}

func TestRemovingAnUnexpiredSoleOwnerIsBlocked(t *testing.T) {
	for name, stmt := range map[string]string{
		"remove": `UPDATE workspace_members SET status = 'removed', removed_at = now()` + ownerWhere,
		"demote": `UPDATE workspace_members SET role_id = md5($1::text || 'r_dev')::uuid` + ownerWhere,
		"expire": `UPDATE workspace_members SET expires_at = now() - interval '1 hour'` + ownerWhere,
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, nil)
			err := r.commit(stmt)
			if err == nil || !strings.Contains(err.Error(), soleOwnerErr) {
				t.Errorf("want the sole-owner refusal, got %v", err)
			}
		})
	}
}
