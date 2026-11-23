package testkit

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// TestActor is a request principal registered with the fake Authenticator, WorkspaceResolver and MemberLookup of a Server.
// Token is the Authorization header value; Actor is what the auth and tenancy middleware must hand to the handler.
type TestActor struct {
	Token     string
	Actor     reqctx.Actor
	Workspace identity.Workspace
}

// Context returns ctx carrying the actor (for service tests that call code below the router).
func (a TestActor) Context(ctx context.Context) context.Context {
	return reqctx.WithActor(ctx, a.Actor)
}

// Actors builds actors over one set of fakes (a Server owns one). Unapproved export (no spec name for the builders).
type Actors struct {
	Authn      *Authenticator
	Workspaces *WorkspaceResolver
	Members    *MemberLookup
	next       func() uuid.UUID
}

var memberTypes = map[reqctx.MemberType]bool{"internal": true, "customer": true, "guest": true}

// Workspace registers a workspace (status "active", "suspended", ...).
func (b *Actors) Workspace(slug, status string) identity.Workspace {
	w := identity.Workspace{ID: b.next(), Slug: slug, Status: status}
	b.Workspaces.Add(w)
	return w
}

// Member registers an active member of ws of the given type (session credential). Customers get a customer and organization id.
// An unknown member type fails the test: the closed list is internal, customer, guest.
func (b *Actors) Member(t testing.TB, ws identity.Workspace, mt reqctx.MemberType) TestActor {
	t.Helper()
	if !memberTypes[mt] {
		t.Fatalf("testkit: unknown member type %q", mt)
	}
	u, sess := b.next(), b.next()
	b.Members.Add(identity.Membership{UserID: u, WorkspaceID: ws.ID, Status: "active", MemberType: mt})
	cred := reqctx.Credential{Kind: "session", ID: sess.String()}
	a := reqctx.Actor{WorkspaceID: ws.ID, UserID: u, MemberType: mt, ActorType: "user", ActorID: u, Credential: cred, SessionID: sess}
	if mt == "customer" {
		a.CustomerID, a.OrganizationID = b.next(), b.next()
	}
	return b.login(ws, a, identity.Principal{UserID: u, ActiveWorkspaceID: ws.ID, Realm: "workspace", Credential: cred}, okResult(sess, uuid.Nil))
}

// APIKey registers a member who authenticates with an API key bound to ws (scopes "read", "write", "admin").
func (b *Actors) APIKey(t testing.TB, ws identity.Workspace, mt reqctx.MemberType, scopes ...string) TestActor {
	t.Helper()
	m := b.Member(t, ws, mt)
	key := b.next()
	cred := reqctx.Credential{Kind: "api_key", ID: key.String(), Scopes: scopes}
	a := m.Actor
	a.ActorType, a.ActorID, a.Credential, a.SessionID = "api_key", key, cred, uuid.Nil
	return b.login(ws, a, identity.Principal{UserID: a.UserID, ActiveWorkspaceID: ws.ID, Realm: "workspace", Credential: cred}, okResult(uuid.Nil, key))
}

// InstanceAdmin is an instance-realm session: no workspace, member type empty.
func (b *Actors) InstanceAdmin() TestActor {
	u, sess := b.next(), b.next()
	cred := reqctx.Credential{Kind: "session", ID: sess.String()}
	a := reqctx.Actor{UserID: u, ActorType: "user", ActorID: u, Credential: cred, SessionID: sess, IsInstanceAdmin: true}
	return b.login(identity.Workspace{}, a, identity.Principal{UserID: u, Realm: "instance", Credential: cred}, okResult(sess, uuid.Nil))
}

// System is the actor of workers and system code: always member type "internal" (D-F00-7), no credential, not registered for HTTP.
func (b *Actors) System(ws identity.Workspace) TestActor {
	id := b.next()
	return TestActor{Workspace: ws, Actor: reqctx.Actor{WorkspaceID: ws.ID, UserID: id, MemberType: "internal", ActorType: "system", ActorID: id, Credential: reqctx.Credential{Kind: "none"}}}
}

// Expire makes the membership of a end at t (tenancy refuses an expired member).
func (b *Actors) Expire(a TestActor, t time.Time) {
	b.Members.Add(identity.Membership{UserID: a.Actor.UserID, WorkspaceID: a.Workspace.ID, Status: "active", MemberType: a.Actor.MemberType, ExpiresAt: &t})
}

func (b *Actors) login(ws identity.Workspace, a reqctx.Actor, p identity.Principal, res router.AuthResult) TestActor {
	tok := "Bearer testkit-" + a.ActorID.String()
	res.P = &p
	b.Authn.Set(tok, res)
	return TestActor{Token: tok, Actor: a, Workspace: ws}
}

func okResult(sess, key uuid.UUID) router.AuthResult {
	r := router.AuthResult{Status: "ok", SessionID: sess}
	if key != uuid.Nil {
		r.ActorID, r.Audience = key, "api"
	}
	return r
}
