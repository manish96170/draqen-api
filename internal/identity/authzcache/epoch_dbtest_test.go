//go:build dbtest

package authzcache_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity/authzcache"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestEpochBumpByTriggerInvalidatesTheCache(t *testing.T) {
	r := newRig(t, nil)
	before := r.workspace(t, wsA)
	_ = r.workspace(t, wsA)
	if n := r.rec.get(authzcache.KindWorkspace, authzcache.OpLoad); n != 1 {
		t.Fatalf("two reads built %d times, want 1", n)
	}
	r.write(t, wsA, `UPDATE role_permissions SET effect = 'deny' WHERE workspace_id = $1 AND role_id = md5($1::text || 'r_dev')::uuid`)
	after := r.workspace(t, wsA)
	if after.RolesEpoch <= before.RolesEpoch {
		t.Errorf("epoch %d -> %d: the trigger must raise it", before.RolesEpoch, after.RolesEpoch)
	}
	if effectOf(before, idOf(wsA, "r_dev")) != "allow" || effectOf(after, idOf(wsA, "r_dev")) != "deny" {
		t.Errorf("before %q after %q: the next load must see the change", effectOf(before, idOf(wsA, "r_dev")), effectOf(after, idOf(wsA, "r_dev")))
	}
	if r.rec.get(authzcache.KindWorkspace, authzcache.OpLoad) != 2 {
		t.Errorf("events %v", r.rec)
	}
	if b := r.workspace(t, wsB); b.RolesEpoch == after.RolesEpoch && effectOf(b, idOf(wsB, "r_dev")) != "allow" {
		t.Error("the change leaked into workspace B")
	}
}

func TestMemberEpochBumpReloadsOnlyThatMember(t *testing.T) {
	r := newRig(t, nil)
	dev, adm := r.actor(t, wsA, "dev"), r.actor(t, wsA, "adm")
	r.write(t, wsA, `UPDATE workspace_members SET status = 'suspended' WHERE workspace_id = $1 AND user_id = md5($1::text || 'dev')::uuid`)
	dev2, adm2 := r.actor(t, wsA, "dev"), r.actor(t, wsA, "adm")
	if dev2.Status != "suspended" || dev2.Epochs.Subject <= dev.Epochs.Subject {
		t.Errorf("dev: %+v -> %+v", dev.Epochs, dev2.Epochs)
	}
	if adm2.Epochs != adm.Epochs || adm2.Status != "active" {
		t.Errorf("adm: %+v -> %+v", adm.Epochs, adm2.Epochs)
	}
	if n := r.rec.get(authzcache.KindActor, authzcache.OpHit); n != 1 {
		t.Errorf("the untouched member should have been a cache hit: %d hits", n)
	}
}

func TestWorkspaceSuspensionNeedsNoEpoch(t *testing.T) {
	r := newRig(t, nil)
	before := r.workspace(t, wsA)
	r.d.OwnerExec(t, `ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY; UPDATE workspaces SET status = 'suspended', suspended_reason = 'admin' WHERE id = '`+wsA.String()+`'; ALTER TABLE workspaces FORCE ROW LEVEL SECURITY`)
	after := r.workspace(t, wsA)
	if after.Status != "suspended" || after.RolesEpoch != before.RolesEpoch {
		t.Errorf("status %q epoch %d -> %d", after.Status, before.RolesEpoch, after.RolesEpoch)
	}
}

func TestRowLevelSecurityStopsAForeignWorkspaceRead(t *testing.T) {
	r := newRig(t, nil)
	r.read(t, wsA, idOf(wsA, "own"), func(_ context.Context, q db.Querier) {
		// no transaction info in the context: only RLS stands between the query and workspace B
		if _, err := r.l.Workspace(context.Background(), q, wsB); !errors.Is(err, authzcache.ErrWorkspaceNotVisible) {
			t.Errorf("workspace: %v", err)
		}
		if _, err := r.l.Epochs(context.Background(), q, wsB, idOf(wsB, "own")); !errors.Is(err, authzcache.ErrWorkspaceNotVisible) {
			t.Errorf("epochs: %v", err)
		}
		s, err := r.l.Actor(context.Background(), q, wsB, idOf(wsB, "own"))
		if err == nil && s.Status == "active" {
			t.Errorf("actor of B read from a tenant of A: %+v", s)
		}
	})
	r.read(t, wsA, idOf(wsA, "own"), func(ctx context.Context, q db.Querier) {
		if _, err := r.l.Workspace(ctx, q, wsB); !errors.Is(err, authzcache.ErrTenantMismatch) {
			t.Errorf("got %v, want ErrTenantMismatch", err)
		}
	})
}

func effectOf(s *authz.WorkspaceSnapshot, role uuid.UUID) string {
	for _, ro := range s.Roles {
		if ro.ID == role && len(ro.Cells) > 0 {
			return ro.Cells[0].Effect
		}
	}
	return ""
}
