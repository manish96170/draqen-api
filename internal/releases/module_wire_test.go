package releases_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
	"github.com/manish96170/draqen-api/internal/releases"
)

// handlers records what Module.Register binds, so the production wiring can be mounted on the test server.
type handlers map[string]router.Handler

func (h handlers) Handle(id string, f router.Handler) { h[id] = f }
func (handlers) Mount(router.Mux)                     {}

// sealStore is the fake store of the wiring tests: the memStore plus the sealed paging of PgStore (one row per page, the same seal and
// binding helpers, fail closed without a key).
type sealStore struct {
	*memStore
	ring releases.Sealer
	seen *bool
}

func (s sealStore) List(_ context.Context, _ db.Querier, ws uuid.UUID, in releases.ListQuery) (releases.Page[releases.Version], error) {
	*s.seen = s.ring != nil
	if s.ring == nil {
		return releases.Page[releases.Version]{}, releases.ErrNoCursorKey
	}
	bind := releases.BindingForTest(ws, "versions")
	after := ""
	if in.After != "" {
		k, err := releases.DecodeCursorForTest(s.ring, "versions", in.After, bind)
		if err != nil {
			return releases.Page[releases.Version]{}, err
		}
		after = k
	}
	var rest []releases.Version
	s.mu.Lock()
	for _, v := range s.rows {
		if v.WorkspaceID == ws && v.DeletedAt == nil && v.SortKey > after {
			rest = append(rest, v)
		}
	}
	s.mu.Unlock()
	if len(rest) == 0 {
		return releases.Page[releases.Version]{}, nil
	}
	first := rest[0]
	for _, v := range rest {
		if v.SortKey < first.SortKey {
			first = v
		}
	}
	end, err := releases.EncodeCursorForTest(s.ring, "versions", first.SortKey, first.ID, bind)
	return releases.Page[releases.Version]{Nodes: []releases.Version{first}, HasNext: len(rest) > 1, EndCursor: end}, err
}

func (s sealStore) ListIssues(ctx context.Context, q db.Querier, v visibility.Composer, a reqctx.Actor, in releases.IssuesQuery) (releases.Page[releases.IssueRow], error) {
	if s.ring == nil {
		return releases.Page[releases.IssueRow]{}, releases.ErrNoCursorKey
	}
	return s.memStore.ListIssues(ctx, q, v, a, in)
}

type wired struct {
	*testkit.Server
	me   testkit.TestActor
	mem  *memStore
	seen *bool
}

// wire registers the production Module on an App (with or without the server key of the deployment) and mounts its handlers on the router.
func wire(t *testing.T, m releases.Module, ring *cursorkey.Ring) wired {
	t.Helper()
	mem, seen := newMem(), new(bool)
	h := handlers{}
	app := &bootstrap.App{DB: &testkit.DB{}, Authz: &testkit.Authorizer{}, Visibility: &testkit.Composer{}, Router: h, Cursors: ring}
	m = releases.WithStoreForTest(m, func(r releases.Sealer) releases.Store { return sealStore{memStore: mem, ring: r, seen: seen} })
	if err := m.Register(app); err != nil {
		t.Fatal(err)
	}
	var routes []router.Route
	for _, r := range gen.Routes {
		if r.Module == "releases" {
			r.Idempotent, r.Entitlement = false, ""
			routes = append(routes, r)
		}
	}
	for _, id := range []string{"listVersions", "createVersion", "getPlanningVersion", "updateVersion", "deleteVersion", "listVersionIssues"} {
		if h[id] == nil {
			t.Fatalf("Register did not bind %s", id)
		}
	}
	s := testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: h})
	return wired{Server: s, me: s.Member(t, s.Workspace("alpha", "active"), "internal"), mem: mem, seen: seen}
}

func (w wired) seed(t *testing.T, names ...string) {
	t.Helper()
	for i, n := range names {
		id := uuid.New()
		w.mem.rows[id] = releases.Version{ID: id, WorkspaceID: w.me.Actor.WorkspaceID, ScopeType: releases.ScopeWorkspace, Name: n,
			State: releases.StatePlanned, SortKey: string(rune('a' + i)), Origin: "native", Version: 1}
	}
}

func testRing(t *testing.T) *cursorkey.Ring {
	t.Helper()
	r, err := cursorkey.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return r
}
