package testkit

import (
	"context"
	"net/http"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

var srvRoutes = []router.Route{
	{Method: "GET", Pattern: "/v1/things", OperationID: "listThings", Auth: "bearer"},
	{Method: "GET", Pattern: "/v1/health", OperationID: "health", Auth: "public"},
	{Method: "GET", Pattern: "/v1/admin", OperationID: "admin", Auth: "instance"},
}

func whoami(seen *reqctx.Actor) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		*seen = reqctx.MustActor(ctx)
		return router.JSON(200, map[string]string{"member_type": string(seen.MemberType)}), nil
	}
}

func okHandler(context.Context, *router.Request) (*router.Response, error) {
	return router.JSON(200, map[string]string{"ok": "1"}), nil
}

func newSrv(t *testing.T, seen *reqctx.Actor) *Server {
	return NewServer(t, ServerOptions{Routes: srvRoutes, Handlers: map[string]router.Handler{
		"listThings": whoami(seen), "health": okHandler, "admin": whoami(seen)}})
}

func TestServerActorsForEveryMemberType(t *testing.T) {
	var seen reqctx.Actor
	s := newSrv(t, &seen)
	ws := s.Workspace("alpha", "active")
	for _, mt := range []reqctx.MemberType{"internal", "customer", "guest"} {
		a := s.Member(t, ws, mt)
		res := s.Do(t, a, "GET", "/v1/things", nil)
		if res.Status != 200 || seen.MemberType != mt || seen.WorkspaceID != ws.ID || seen.UserID != a.Actor.UserID {
			t.Fatalf("%s: status %d actor %+v", mt, res.Status, seen)
		}
	}
	key := s.APIKey(t, ws, "internal", "read")
	if res := s.Do(t, key, "GET", "/v1/things", nil); res.Status != 200 || seen.ActorType != "api_key" || seen.ActorID != key.Actor.ActorID {
		t.Fatalf("api key: %d %+v", res.Status, seen)
	}
	if res := s.Do(t, s.InstanceAdmin(), "GET", "/v1/admin", nil); res.Status != 200 || !seen.IsInstanceAdmin {
		t.Fatalf("instance admin: %d %+v", res.Status, seen)
	}
	if sys := s.System(ws); sys.Actor.MemberType != "internal" || sys.Actor.ActorType != "system" {
		t.Fatalf("system actor: %+v", sys.Actor)
	}
}

func TestServerFailsClosedAndChecksProblemSchema(t *testing.T) {
	var seen reqctx.Actor
	s := newSrv(t, &seen)
	ws := s.Workspace("alpha", "active")
	if res := s.Do(t, TestActor{}, "GET", "/v1/things", nil); res.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous on a bearer route: %d", res.Status)
	}
	if res := s.Do(t, TestActor{}, "GET", "/v1/health", nil); res.Status != 200 {
		t.Fatalf("public route: %d", res.Status)
	}
	member := s.Member(t, ws, "internal")
	if res := s.Do(t, member, "GET", "/v1/admin", nil); res.Status != http.StatusForbidden {
		t.Fatalf("workspace member on an instance route: %d", res.Status)
	}
	s.Expire(member, s.Clock.Now().Add(-1))
	if res := s.Do(t, member, "GET", "/v1/things", nil); res.Status != http.StatusForbidden {
		t.Fatalf("expired member: %d", res.Status)
	}
	if res := s.Do(t, member, "GET", "/v1/nope", nil); res.Status != http.StatusNotFound {
		t.Fatalf("unknown route: %d", res.Status)
	}
}

func TestServerRefusesUnknownMemberType(t *testing.T) {
	ft := &fatalRecorder{TB: t}
	s := NewServer(t, ServerOptions{Routes: srvRoutes, Handlers: map[string]router.Handler{"listThings": whoami(new(reqctx.Actor)), "health": okHandler, "admin": whoami(new(reqctx.Actor))}})
	func() {
		defer func() { _ = recover() }()
		s.Member(ft, s.Workspace("a", "active"), "root")
	}()
	if !ft.fatal {
		t.Fatal("an unknown member type must fail the test")
	}
}

type fatalRecorder struct {
	testing.TB
	fatal bool
}

func (f *fatalRecorder) Fatalf(string, ...any) { f.fatal = true; panic("fatal") }

func TestServerHandlerUsesTestDB(t *testing.T) {
	d := NewDB(t)
	s := NewServer(t, ServerOptions{Routes: srvRoutes, Handlers: map[string]router.Handler{
		"health": func(ctx context.Context, r *router.Request) (*router.Response, error) {
			var u string
			err := d.Pool().QueryRow(ctx, `SELECT current_user`).Scan(&u)
			return router.JSON(200, map[string]string{"db_user": u}), err
		},
		"listThings": whoami(new(reqctx.Actor)), "admin": whoami(new(reqctx.Actor))}})
	var out map[string]string
	s.Do(t, TestActor{}, "GET", "/v1/health", nil).JSON(t, &out)
	if out["db_user"] != "draqen_app" {
		t.Fatalf("%v", out)
	}
}
