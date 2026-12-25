package visibility

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func arche(name string) archetype {
	for _, a := range archetypes() {
		if a.name == name {
			return a
		}
	}
	panic(name)
}

func sqlOf(t *testing.T, c Composer, a archetype, e Entity, pin uuid.UUID) string {
	t.Helper()
	got, err := compose(t, c, a, &fakeQ{teams: baseTeams()}, e, pin)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := toSQL(t, got)
	return s
}

func TestTrivialAndDenyAll(t *testing.T) {
	c, _ := newTestComposer(t, newWorld(archetypes()), "org")
	if s := sqlOf(t, c, arche("owner_member_of_all_teams"), "project", uuid.Nil); s != "(p.workspace_id = $1::uuid AND p.deleted_at IS NULL)" {
		t.Fatalf("trivial: %s", s)
	}
	got, err := compose(t, c, arche("no_grant"), &fakeQ{teams: baseTeams()}, "issue", uuid.Nil)
	if err != nil || !got.DenyAll() || got.HiddenCount() != nil {
		t.Fatalf("%+v %v", got, err)
	}
	if s, _ := toSQL(t, got); s != "FALSE" {
		t.Fatalf("a caller that ignores DenyAll must still get no rows: %s", s)
	}
}

func TestLayerOrderIsFixedWhateverTheRegistrationOrder(t *testing.T) {
	w := newWorld(archetypes())
	clk := clock.Fake(t0)
	ps := []LayerProvider{fakeL1b{}, NewL3Permission(nil), NewL2MemberType(nil, fakeFilter{}, fakeSrc("org")), NewL1cOrg(nil), NewL1Teams(w, nil)}
	rev := NewComposerWith(authzOf(t, w, clk), Options{Clock: clk}, ps...)
	fwd, _ := newTestComposer(t, w, "org")
	for _, n := range []string{"team_scoped_cell", "own_only", "customer_org_mode"} {
		if a, b := sqlOf(t, rev, arche(n), "issue", uuid.Nil), sqlOf(t, fwd, arche(n), "issue", uuid.Nil); a != b {
			t.Fatalf("%s: order depends on registration:\n%s\n%s", n, a, b)
		}
	}
	s := sqlOf(t, fwd, arche("own_only"), "issue", uuid.Nil)
	if strings.Index(s, "team_id = ANY") >= strings.Index(s, "security_level_id") || strings.Index(s, "security_level_id") >= strings.Index(s, "created_by_id") {
		t.Fatal(s)
	}
}

func TestPinnedTeam(t *testing.T) {
	c, _ := newTestComposer(t, newWorld(archetypes()), "org")
	s := sqlOf(t, c, arche("developer"), "issue", tm0)
	if s != "(i.workspace_id = $1::uuid AND i.deleted_at IS NULL) AND (i.team_id = $2::uuid) AND (i.security_level_id IS NULL)" {
		t.Fatal(s)
	}
	for _, pin := range []uuid.UUID{tm2, nid(777)} {
		if s := sqlOf(t, c, arche("developer"), "issue", pin); !strings.Contains(s, "FALSE") {
			t.Fatalf("a team the actor cannot see must be FALSE: %s", s)
		}
	}
	if s := sqlOf(t, c, arche("team_scoped_cell"), "issue", tm0); !strings.Contains(s, "FALSE") {
		t.Fatalf("a team outside the allowing cell: %s", s)
	}
	if s := sqlOf(t, c, arche("team_scoped_cell"), "issue", tm1); strings.Contains(s, "ANY") {
		t.Fatalf("= ANY must not stack on = $T: %s", s)
	}
}

type badAuthz struct {
	authz.Authorizer
	plan authz.Plan
	err  error
}

func (b badAuthz) Plan(context.Context, reqctx.Actor, string) (authz.Plan, error) {
	return b.plan, b.err
}

type termPlan struct {
	terms []authz.Term
	deny  bool
}

func (p termPlan) Trivial() (bool, bool) { return false, p.deny }
func (p termPlan) Clauses() int          { return 1 }
func (p termPlan) Terms() []authz.Term   { return p.terms }

func TestUnknownTermsFailClosed(t *testing.T) {
	spec, _ := DefaultRegistry().Get("issue")
	team := authz.Term{Kind: authz.TermIn, Col: authz.ColTeam, IDs: []uuid.UUID{tm0}}
	for name, c := range map[string]struct {
		terms    []authz.Term
		none     bool
		allow    int
		deny     int
		wantErr  error
		denyKept bool
	}{
		"unknown kind in an allow group":     {terms: []authz.Term{{Kind: "weird", Col: authz.ColTeam, IDs: team.IDs}}, none: true},
		"unknown column in an allow group":   {terms: []authz.Term{{Kind: authz.TermIn, Col: "mystery", IDs: team.IDs}}, none: true},
		"unknown kind in a deny group":       {terms: []authz.Term{{Kind: authz.TermAll, Group: 1}, {Kind: "weird", Group: 2, Negated: true}}, none: true},
		"deny group with a bad term + known": {terms: []authz.Term{{Kind: authz.TermAll, Group: 1}, {Kind: "weird", Group: 2, Negated: true}, {Kind: authz.TermIn, Col: authz.ColProject, IDs: team.IDs, Group: 2, Negated: true}}, allow: 1, deny: 1},
		"mixed signs":                        {terms: []authz.Term{{Kind: authz.TermAll, Group: 1}, {Kind: authz.TermAll, Group: 1, Negated: true}}, wantErr: ErrBadPlan},
		"in without ids":                     {terms: []authz.Term{{Kind: authz.TermIs, Col: authz.ColCreatedBy}}, none: true},
		"unconditional deny":                 {terms: []authz.Term{{Kind: authz.TermAll, Group: 1}, {Kind: authz.TermAll, Group: 2, Negated: true}}, none: true},
		"status category as ids":             {terms: []authz.Term{{Kind: authz.TermIn, Col: authz.ColStatusCat, IDs: team.IDs}}, none: true},
		"no terms":                           {none: true},
	} {
		p, err := buildPred(c.terms, spec, uuid.Nil)
		if !errors.Is(err, c.wantErr) || (err == nil && (p.none != c.none || len(p.allow) != c.allow || len(p.deny) != c.deny)) {
			t.Errorf("%s: %+v %v", name, p, err)
		}
	}
	// the same refusals through Compose: nothing wider than FALSE is ever produced
	w := newWorld(archetypes())
	clk := clock.Fake(t0)
	ps := []LayerProvider{NewL1Teams(w, nil), NewL1cOrg(nil), NewL2MemberType(nil, fakeFilter{}, fakeSrc("org")), NewL3Permission(nil), fakeL1b{}}
	c := NewComposerWith(badAuthz{plan: termPlan{terms: []authz.Term{{Kind: "weird", Group: 1}}}}, Options{Clock: clk}, ps...)
	if s := sqlOf(t, c, arche("developer"), "issue", uuid.Nil); s != "FALSE" {
		t.Fatal(s)
	}
}
