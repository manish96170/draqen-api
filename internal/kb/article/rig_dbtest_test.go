//go:build dbtest

package article_test

import (
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/kb/category"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var bg = context.Background()

func uid(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte("kb06/"+tag)) }

const seedTmpl = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES (':U:', 'human', 'u-:WS:@example.test', 'u', now());
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key, is_protected) VALUES (md5(':WS:' || 'r')::uuid, ':WS:', 'developer', 'Dev', 'internal', 'a', false);
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at)
  VALUES (md5(':WS:' || 'm')::uuid, ':WS:', ':U:', 'internal', md5(':WS:' || 'r')::uuid, 'active', now());
INSERT INTO customer_tiers (id, workspace_id, key, name, sort_key) VALUES (':T1:', ':WS:', 't1', 'T1', 'a'), (':T2:', ':WS:', 't2', 'T2', 'b');
INSERT INTO customers (id, workspace_id, name, slug, tier_id) VALUES (':C1:', ':WS:', 'c1', 'c1', ':T1:'), (':C2:', ':WS:', 'c2', 'c2', NULL), (':C3:', ':WS:', 'c3', 'c3', ':T2:');
`

type rig struct {
	tdb  *testkit.TestDB
	h    db.DB
	svc  *article.Service
	cats *category.Service
	auth *testkit.Authorizer
	ctx  context.Context
	seq  atomic.Int64
	ring *cursorkey.Ring
}

// newRig opens a database and seeds each workspace (one internal author, three customers, two tiers).
func newRig(t *testing.T, workspaces ...uuid.UUID) *rig {
	t.Helper()
	return newRigAuth(t, nil, workspaces...)
}

// newRigAuth is newRig with a given authorizer (the real engine of the authorization tests); nil is the permissive stub.
func newRigAuth(t *testing.T, az authz.Authorizer, workspaces ...uuid.UUID) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 12, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &rig{tdb: tdb, h: h, auth: &testkit.Authorizer{}}
	if az == nil {
		az = r.auth
	}
	r.ctx = events.WithDeps(bg, events.Deps{Catalogue: catalogue})
	if r.ring, err = cursorkey.New([]byte(strings.Repeat("k", 32))); err != nil {
		t.Fatal(err)
	}
	next := func() uuid.UUID {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(r.seq.Add(1)))
		return uuid.NewSHA1(uuid.NameSpaceOID, append([]byte("kb06/id/"+t.Name()), b[:]...))
	}
	if r.svc, err = article.New(h, az, article.PgStore{}, next, r.ring); err != nil {
		t.Fatal(err)
	}
	if r.cats, err = category.New(h, az, category.PgStore{}, next); err != nil {
		t.Fatal(err)
	}
	for _, ws := range workspaces {
		rp := strings.NewReplacer(":WS:", ws.String(), ":U:", uid("u/"+ws.String()).String(), ":T1:", uid("t1/"+ws.String()).String(),
			":T2:", uid("t2/"+ws.String()).String(), ":C1:", uid("c1/"+ws.String()).String(), ":C2:", uid("c2/"+ws.String()).String(), ":C3:", uid("c3/"+ws.String()).String())
		tdb.OwnerExec(t, rp.Replace(seedTmpl))
	}
	return r
}

func catalogue(typ string) (events.CatEvent, bool) {
	switch typ {
	case "kb_article.created":
		return events.CatEvent{Type: typ, Visibility: "internal", Idempotency: "V", Ordering: "E"}, true
	case "kb_article.updated", "kb_article.deleted", "kb_article.unpublished", "kb_category.created", "kb_category.updated", "kb_category.deleted":
		return events.CatEvent{Type: typ, Visibility: "customer", Idempotency: "V", Ordering: "E"}, true
	}
	return events.CatEvent{}, false
}

func internal(ws uuid.UUID) reqctx.Actor {
	u := uid("u/" + ws.String())
	return reqctx.Actor{WorkspaceID: ws, UserID: u, ActorID: u, MemberType: "internal", ActorType: "user"}
}

// viewer kinds of the hidden-article matrix. Customers C1 (tier T1), C2 (no tier), C3 (tier T2).
func customer(ws uuid.UUID, n int) reqctx.Actor {
	c := uid("c" + string(rune('0'+n)) + "/" + ws.String())
	return reqctx.Actor{WorkspaceID: ws, UserID: uid("cu/" + c.String()), MemberType: "customer", ActorType: "user", CustomerID: c}
}

func ptr[T any](v T) *T { return &v }

func code(err error) string {
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		return ""
	}
	if c, ok := ae.Extensions["code"].(string); ok {
		return c
	}
	if len(ae.Fields) > 0 {
		return ae.Fields[0].Code
	}
	return string(ae.Code)
}

func (r *rig) cat(t *testing.T, ws uuid.UUID, name string, aud kb.Audience, parent *uuid.UUID) kb.Category {
	t.Helper()
	c, err := r.cats.Create(r.ctx, internal(ws), category.CreateInput{Name: name, Audience: aud, ParentID: parent})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (r *rig) create(t *testing.T, ws uuid.UUID, in article.CreateInput) article.Article {
	t.Helper()
	a, err := r.svc.Create(r.ctx, internal(ws), in)
	if err != nil {
		t.Fatalf("create %q: %v", in.Title, err)
	}
	return a
}

// owner runs statements as the schema owner. :WS: in sql is replaced by ws and the workspace GUC is set first (no placeholders: the
// statements are literal, built from uuids only).
func (r *rig) owner(t *testing.T, ws uuid.UUID, sql string) {
	t.Helper()
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+ws.String()+"', false);\n"+strings.ReplaceAll(sql, ":WS:", ws.String()))
}

// ownerQuery runs sql as the schema owner with the workspace GUC set and scans one int.
func (r *rig) ownerInt(t *testing.T, ws uuid.UUID, sql string, args ...any) (n int) {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	if err := cn.QueryRow(bg, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// publish forces an article to the published state the way KB-07 will leave it (the publish service is not built yet).
func (r *rig) publish(t *testing.T, ws, id uuid.UUID) {
	t.Helper()
	r.owner(t, ws, `SET CONSTRAINTS ALL DEFERRED;
UPDATE kb_article_versions v SET state = 'published' FROM kb_articles a WHERE a.id = '`+id.String()+`' AND v.id = a.draft_version_id;
UPDATE kb_articles SET status = 'published', published_version_id = draft_version_id, draft_version_id = NULL, published_at = now() WHERE id = '`+id.String()+`';`)
}
