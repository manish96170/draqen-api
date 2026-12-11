//go:build dbtest

package issueviews_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/issueviews"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func (w *world) owner(t *testing.T, sql string) {
	t.Helper()
	w.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+w.ws.String()+"', false);\n"+sql)
}

// checked is the authorization transaction of the handlers: the view is visible to the user and its team is returned.
func (w *world) checked(t *testing.T, k issueviews.Key) uuid.UUID {
	t.Helper()
	var team uuid.UUID
	w.tx(t, k.Workspace, func(ctx context.Context, q db.Querier) (err error) { team, err = w.store.ViewTeam(ctx, q, k); return })
	return team
}

func (w *world) reset(k issueviews.Key, team uuid.UUID) error {
	return w.h.WithTx(bg, db.TxOptions{Workspace: k.Workspace}, func(ctx context.Context, tx db.Tx) error {
		return w.store.Reset(ctx, tx, k, team)
	})
}

func TestWriteAfterViewSoftDeleted(t *testing.T) {
	w := newWorld(t)
	k := w.key(w.u1, w.shared)
	if _, err := w.put(t, k, `{"layout":"table"}`, nil); err != nil {
		t.Fatal(err)
	}
	team := w.checked(t, k)
	w.owner(t, `UPDATE saved_views SET deleted_at = now() WHERE id = '`+w.shared.String()+`'`)
	if _, err := w.put(t, k, `{"layout":"list"}`, nil); !errors.Is(err, issueviews.ErrViewNotFound) {
		t.Fatalf("put after soft delete: %v", err)
	}
	if err := w.reset(k, team); !errors.Is(err, issueviews.ErrViewNotFound) {
		t.Fatalf("reset after soft delete: %v", err)
	}
	if st := w.get(t, k); st.Version != 1 || string(st.Display) != `{"layout": "table"}` {
		t.Fatalf("row changed after the view was deleted: %+v", st)
	}
	if _, err := w.put(t, w.key(w.u2, w.shared), `{"layout":"list"}`, ptr(0)); !errors.Is(err, issueviews.ErrViewNotFound) {
		t.Fatalf("create after soft delete: %v", err)
	}
	if st := w.get(t, w.key(w.u2, w.shared)); st.Version != 0 {
		t.Fatalf("row created for a deleted view: %+v", st)
	}
}

func TestWriteAfterShareRevoked(t *testing.T) {
	w := newWorld(t)
	k := w.key(w.u2, w.priv)
	w.owner(t, `INSERT INTO saved_view_shares (id, workspace_id, saved_view_id, target_type, target_id)
		VALUES (gen_random_uuid(), '`+w.ws.String()+`', '`+w.priv.String()+`', 'user', '`+w.u2.String()+`')`)
	team := w.checked(t, k)
	if _, err := w.put(t, k, `{"layout":"table"}`, nil); err != nil {
		t.Fatalf("shared put: %v", err)
	}
	w.owner(t, `DELETE FROM saved_view_shares WHERE saved_view_id = '`+w.priv.String()+`'`)
	if _, err := w.put(t, k, `{"layout":"list"}`, nil); !errors.Is(err, issueviews.ErrViewNotFound) {
		t.Fatalf("put after revoke: %v", err)
	}
	if err := w.reset(k, team); !errors.Is(err, issueviews.ErrViewNotFound) {
		t.Fatalf("reset after revoke: %v", err)
	}
	if st := w.get(t, k); st.Version != 1 {
		t.Fatalf("row changed after the share was revoked: %+v", st)
	}
}

func TestWriteWithOtherTeamFails(t *testing.T) {
	w := newWorld(t)
	k := w.key(w.u1, w.shared)
	if err := w.reset(k, uuid.New()); !errors.Is(err, issueviews.ErrViewNotFound) {
		t.Fatalf("reset with a team other than the authorized one: %v", err)
	}
}

func TestResetFromOtherWorkspaceFails(t *testing.T) {
	w := newWorld(t)
	if _, err := w.put(t, w.key(w.u1, w.shared), `{"layout":"table"}`, nil); err != nil {
		t.Fatal(err)
	}
	spoof := issueviews.Key{Workspace: w.ws, User: w.u1, View: w.shared}
	w.tx(t, w.otherWS, func(ctx context.Context, q db.Querier) error {
		if err := w.store.Reset(ctx, q, spoof, uuid.Nil); !errors.Is(err, issueviews.ErrViewNotFound) {
			t.Errorf("cross-workspace reset: %v", err)
		}
		return nil
	})
	if st := w.get(t, spoof); st.Version != 1 {
		t.Fatalf("workspace B deleted workspace A's row: %+v", st)
	}
}
