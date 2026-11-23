package visibility

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

func TestFixB06EveryIssueIsAudited(t *testing.T) {
	s := &sink{}
	o := NewOverrideAuditor(s.audit)
	a, lvl := reqctx.Actor{WorkspaceID: wsID, UserID: usr(1)}, nid(400)
	for i := 0; i < 3; i++ {
		if err := o.Record(context.Background(), a, lvl, nid(500+i%2)); err != nil {
			t.Fatal(err)
		}
	}
	if s.n.Load() != 3 {
		t.Fatalf("each override use needs its own audit: %d", s.n.Load())
	}
	if err := o.Record(context.Background(), a, lvl, uuid.Nil); !errors.Is(err, ErrBadDeps) {
		t.Fatal("an audit without an issue is refused")
	}
}

func TestFixM01RealCommentAtoms(t *testing.T) {
	c, _ := newTestComposer(t, newWorld(archetypes()), "org")
	a, q := arche("developer"), &fakeQ{teams: baseTeams()}
	for _, atom := range []string{"comment.read.external", "comment.read.internal"} {
		if _, err := c.Compose(txCtx(q, usr(a.n), epA), q, Request{Actor: a.actor(), Atom: atom, Entity: "comment", Alias: "c", Mode: List}); err != nil {
			t.Errorf("%s: %v", atom, err)
		}
	}
	if _, err := c.Compose(txCtx(q, usr(a.n), epA), q, Request{Actor: a.actor(), Atom: "comment.read", Entity: "comment", Alias: "c", Mode: List}); err == nil {
		t.Error("comment.read is not a catalogue atom")
	}
}

var _ = uuid.Nil

func TestFixB05MachineCredentialsGetNoOverride(t *testing.T) {
	w := newWorld(archetypes())
	w.ws.Roles[0].Cells = append(w.ws.Roles[0].Cells, allowAtoms("workspace", uuid.Nil, nil, "security.level.override")...)
	eng, q := authzOf(t, w, clock.Fake(t0)), &fakeQ{}
	base := arche("owner_member_of_all_teams").actor()
	base.ActorType, base.Credential = "user", reqctx.Credential{Kind: "session"}
	cases := map[string]func(a *reqctx.Actor){
		"session": func(*reqctx.Actor) {},
		"api key": func(a *reqctx.Actor) {
			a.ActorType, a.Credential = "api_key", reqctx.Credential{Kind: "api_key", Scopes: []string{"admin"}}
		},
		"oauth":    func(a *reqctx.Actor) { a.ActorType, a.Credential = "app", reqctx.Credential{Kind: "oauth"} },
		"app user": func(a *reqctx.Actor) { a.ActorType, a.Credential = "app", reqctx.Credential{Kind: "app_user"} },
		"user key": func(a *reqctx.Actor) { a.Credential = reqctx.Credential{Kind: "api_key"} },
		"rule":     func(a *reqctx.Actor) { a.ActorType = "rule" },
		"view-as":  func(a *reqctx.Actor) { a.ViewAsID, a.OnBehalfOf = nid(2222), nid(2223) },
	}
	for name, mod := range cases {
		a := base
		mod(&a)
		got, err := LevelOverride(txCtx(q, a.UserID, epA), eng, fakeSet{val: "true"}, q, a)
		if err != nil || got != (name == "session") {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

type recL1b struct{ seen *[]uuid.UUID }

func (recL1b) Layer() Layer       { return L1bSecurity }
func (recL1b) Entities() []Entity { return []Entity{"issue", "comment"} }
func (r recL1b) Fragment(_ context.Context, _ db.Querier, req Request, s *authz.ActorSnapshot) (sqlb.Fragment, Meta, error) {
	*r.seen = append(*r.seen, s.UserID)
	return lit(req.Alias + ".security_level_id IS NULL"), Meta{}, nil
}

func TestFixViewAsAppliesAdminSecurityLayer(t *testing.T) {
	w := newWorld(archetypes())
	var seen []uuid.UUID
	clk := clock.Fake(t0)
	c := NewComposerWith(authzOf(t, w, clk), Options{Clock: clk}, NewL1Teams(w, nil), NewL1cOrg(nil),
		NewL2MemberType(nil, fakeFilter{}, fakeSrc("org")), NewL3Permission(nil), recL1b{&seen})
	q := &fakeQ{teams: baseTeams()}
	a := arche("customer_org_mode").actor()
	a.ViewAsID, a.OnBehalfOf = nid(2222), usr(3)
	if _, err := c.Compose(txCtx(q, a.UserID, epA), q, Request{Actor: a, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[0] != a.UserID || seen[1] != usr(3) {
		t.Fatalf("L1b must run for target and admin: %v", seen)
	}
}
