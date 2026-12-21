//go:build dbtest

package releases_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/releases"
)

func TestPrivateTeamVersionsHiddenFromNonMembers(t *testing.T) {
	r := newRig(t, "f")
	r.add(t, "open", releases.ScopeTeam, &r.t1, nil)
	r.add(t, "closed", releases.ScopeTeam, &r.tp, nil)
	r.add(t, "everyone", releases.ScopeWorkspace, nil, nil)
	stranger := uuid.New()
	g, _ := collect(t, r, releases.ListQuery{Viewer: &stranger}, 10)
	if fmt.Sprint(g) != "[open everyone]" {
		t.Errorf("non-member sees %v", g)
	}
	r.tdb.OwnerExec(t, fmt.Sprintf(`SELECT set_config('app.workspace_id', '%s', false);
INSERT INTO team_members (workspace_id, team_id, user_id) VALUES ('%s', '%s', '%s')`, r.ws, r.ws, r.tp, r.member))
	if g, _ := collect(t, r, releases.ListQuery{Viewer: &r.member}, 10); fmt.Sprint(g) != "[open closed everyone]" {
		t.Errorf("member sees %v", g)
	}
	r.tx(t, func(ctx context.Context, tx db.Tx) error {
		if ok, err := r.store.TeamVisible(ctx, tx, r.ws, stranger, r.tp); err != nil || ok {
			t.Errorf("TeamVisible for a stranger: %v %v", ok, err)
		}
		if ok, err := r.store.TeamVisible(ctx, tx, r.ws, r.member, r.tp); err != nil || !ok {
			t.Errorf("TeamVisible for a member: %v %v", ok, err)
		}
		return nil
	})
}

func TestSortKeyBeforeReordersAndTenantIsolation(t *testing.T) {
	r := newRig(t, "g")
	a := r.add(t, "a", releases.ScopeWorkspace, nil, nil)
	b := r.add(t, "b", releases.ScopeWorkspace, nil, nil)
	c := r.add(t, "c", releases.ScopeWorkspace, nil, nil)
	r.tx(t, func(ctx context.Context, tx db.Tx) error {
		key, err := r.store.SortKeyBefore(ctx, tx, r.ws, &a.ID) // before the first
		if err != nil || key >= a.SortKey {
			t.Fatalf("before first: %q %v (first is %q)", key, err, a.SortKey)
		}
		if _, err := r.store.Update(ctx, tx, r.ws, c.ID, 1, releases.Change{SortKey: &key}); err != nil {
			t.Fatal(err)
		}
		mid, err := r.store.SortKeyBefore(ctx, tx, r.ws, &b.ID) // between a and b
		if err != nil || mid <= a.SortKey || mid >= b.SortKey {
			t.Fatalf("between: %q %v (a %q b %q)", mid, err, a.SortKey, b.SortKey)
		}
		if _, err := r.store.SortKeyBefore(ctx, tx, r.ws, ptr(uuid.New())); !errors.Is(err, releases.ErrNotFound) {
			t.Fatalf("unknown anchor: %v", err)
		}
		return nil
	})
	if got, _ := collect(t, r, releases.ListQuery{}, 10); fmt.Sprint(got) != "[c a b]" {
		t.Errorf("order after the move: %v", got)
	}
	other := newRig(t, "h") // RULE-38: another tenant's id is not found, never forbidden
	err := other.h.WithTx(other.ctx, db.TxOptions{Workspace: other.ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := r.store.Get(ctx, tx, other.ws, a.ID)
		return err
	})
	if !errors.Is(err, releases.ErrNotFound) {
		t.Fatalf("cross-tenant get: %v", err)
	}
	if got, _ := collect(t, other, releases.ListQuery{}, 10); len(got) != 0 {
		t.Fatalf("cross-tenant list: %v", got)
	}
}
