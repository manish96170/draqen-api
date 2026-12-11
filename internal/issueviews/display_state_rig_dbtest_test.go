//go:build dbtest

package issueviews_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/issueviews"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var bg = context.Background()

// id derives a stable uuid from a tag, like the seed SQL does.
func id(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(tag)) }

const seedTmpl = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES (':U1:', 'human', 'u1-:WS:@example.test', 'u1', now()), (':U2:', 'human', 'u2-:WS:@example.test', 'u2', now());
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key, is_protected) VALUES (md5(':WS:' || 'r')::uuid, ':WS:', 'developer', 'Dev', 'internal', 'a', false);
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at)
  SELECT md5(':WS:' || u)::uuid, ':WS:', u, 'internal', md5(':WS:' || 'r')::uuid, 'active', now() FROM unnest(ARRAY[':U1:', ':U2:']::uuid[]) u;
INSERT INTO saved_views (id, workspace_id, entity_type, scope, owner_id, name, customer_visible, sort_key) VALUES
  (':VW:', ':WS:', 'issue', 'workspace', ':U1:', 'shared', true, 'a'),
  (':VP:', ':WS:', 'issue', 'personal', ':U1:', 'private', true, 'b'),
  (':VD:', ':WS:', 'issue', 'workspace', ':U1:', 'gone', true, 'c');
UPDATE saved_views SET deleted_at = now() WHERE id = ':VD:';
`

type world struct {
	h              db.DB
	ws, u1, u2     uuid.UUID
	shared, priv   uuid.UUID
	deleted        uuid.UUID
	store          issueviews.PgDisplayStore
	tdb            *testkit.TestDB
	otherWS, other uuid.UUID
}

func seed(t *testing.T, tdb *testkit.TestDB, tag string) (ws, u1, u2, vw, vp, vd uuid.UUID) {
	ws, u1, u2, vw, vp, vd = id(tag+"ws"), id(tag+"u1"), id(tag+"u2"), id(tag+"vw"), id(tag+"vp"), id(tag+"vd")
	r := strings.NewReplacer(":WS:", ws.String(), ":U1:", u1.String(), ":U2:", u2.String(), ":VW:", vw.String(), ":VP:", vp.String(), ":VD:", vd.String())
	tdb.OwnerExec(t, r.Replace(seedTmpl))
	return
}

func newWorld(t *testing.T) *world {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	w := &world{h: h, tdb: tdb}
	w.ws, w.u1, w.u2, w.shared, w.priv, w.deleted = seed(t, tdb, "a")
	w.otherWS, w.other, _, _, _, _ = seed(t, tdb, "b")
	return w
}

// tx runs fn as a tenant transaction of workspace ws (RLS applies).
func (w *world) tx(t *testing.T, ws uuid.UUID, fn func(ctx context.Context, q db.Querier) error) {
	t.Helper()
	if err := w.h.WithTx(bg, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error { return fn(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
}

func (w *world) put(t *testing.T, k issueviews.Key, display string, exp *int) (issueviews.State, error) {
	t.Helper()
	d, err := issueviews.ParseDisplay([]byte(display), "display")
	if err != nil {
		t.Fatal(err)
	}
	var st issueviews.State
	err = w.h.WithTx(bg, db.TxOptions{Workspace: k.Workspace}, func(ctx context.Context, tx db.Tx) error {
		var perr error
		st, perr = w.store.Replace(ctx, tx, k, uuid.Nil, issueviews.PutInput{Display: d, CollapsedGroups: []string{"g"}, Expected: exp})
		return perr
	})
	return st, err
}

func (w *world) get(t *testing.T, k issueviews.Key) (st issueviews.State) {
	t.Helper()
	w.tx(t, k.Workspace, func(ctx context.Context, q db.Querier) (err error) { st, err = w.store.Read(ctx, q, k); return })
	return
}

func (w *world) key(user, view uuid.UUID) issueviews.Key {
	return issueviews.Key{Workspace: w.ws, User: user, View: view}
}
