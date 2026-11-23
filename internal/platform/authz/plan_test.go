package authz_test

import (
	"math/rand"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var (
	teams    = []uuid.UUID{tm0, tm1, tm2, tm3, id(34)}
	projects = []uuid.UUID{prj1, prj2, id(43)}
	types    = []uuid.UUID{id(91), id(92)}
	custs    = []uuid.UUID{cus1, cus9, id(52)}
	labels   = []uuid.UUID{lbl1, id(62), id(63)}
	cats     = []string{"triage", "started", "completed"}
)

func pick(r *rand.Rand, s []uuid.UUID) uuid.UUID { return s[r.Intn(len(s))] }

func randCell(r *rand.Rand) authz.Cell {
	c := authz.Cell{Atom: "issue.read", Effect: []string{"allow", "allow", "deny"}[r.Intn(3)], ScopeType: "workspace"}
	switch r.Intn(7) {
	case 1:
		c.ScopeType, c.ScopeID = "team", pick(r, teams)
	case 2:
		c.ScopeType, c.ScopeID = "project", pick(r, projects)
	case 3:
		c.ScopeType, c.ScopeID = "issue_type", pick(r, types)
	case 4:
		c.ScopeType, c.ScopeID = "customer", pick(r, custs)
	case 5:
		c.ScopeType, c.ScopeID = "label", pick(r, labels)
	}
	for _, op := range []string{"own_only", "same_customer", "status_category_in", "bogus_op"} {
		if r.Intn(5) == 0 {
			k := authz.Cond{Op: op}
			if op == "status_category_in" {
				k.Values = cats[:1+r.Intn(2)]
			}
			c.Conds = append(c.Conds, k)
		}
	}
	return c
}

func randWorld(r *rand.Rand) (*world, reqctx.Actor) {
	ws := baseWorkspace()
	ws.Teams = map[uuid.UUID]authz.TeamNode{tm1: {Ancestors: []uuid.UUID{tm0}, InheritAccess: r.Intn(2) == 0},
		tm3: {Ancestors: []uuid.UUID{tm0}, InheritAccess: r.Intn(2) == 0}, id(34): {Ancestors: []uuid.UUID{tm3, tm0}, InheritAccess: r.Intn(2) == 0}}
	for i := 0; i < 4; i++ {
		role := authz.Role{ID: id(200 + i), MemberType: "internal"}
		for n := r.Intn(6); n > 0; n-- {
			role.Cells = append(role.Cells, randCell(r))
		}
		ws.Roles = append(ws.Roles, role)
	}
	snap := actorSnap(user, id(200), "internal")
	snap.CustomerID = pick(r, custs)
	for n := r.Intn(4); n > 0; n-- {
		a := asg(id(200+r.Intn(4)), "workspace", uuid.Nil)
		if r.Intn(2) == 0 {
			a.ScopeType, a.ScopeID = "team", pick(r, teams)
		}
		snap.Assignments = append(snap.Assignments, a)
	}
	act := reqctx.Actor{WorkspaceID: wsID, UserID: user, MemberType: "internal", ActorType: "user", Credential: reqctx.Credential{Kind: "session"}}
	if r.Intn(4) == 0 {
		act.ActorType, act.Credential = "api_key", reqctx.Credential{Kind: "api_key", Scopes: []string{"read"}, TeamRestriction: []uuid.UUID{tm0, tm1, tm3}}
	}
	return &world{ws: ws, actors: map[uuid.UUID]*authz.ActorSnapshot{user: snap}}, act
}

func randRow(r *rand.Rand) row {
	rw := row{team: pick(r, teams), project: pick(r, projects), itype: pick(r, types), customer: pick(r, custs), creator: id(900 + r.Intn(3)),
		assignees: []uuid.UUID{id(900 + r.Intn(3))}, cat: cats[r.Intn(3)]}
	if r.Intn(3) > 0 {
		rw.labels = []uuid.UUID{pick(r, labels)}
	}
	if r.Intn(2) == 0 {
		rw.assignees = append(rw.assignees, user)
	}
	if r.Intn(6) == 0 {
		rw.creator = user
	}
	return rw
}

func TestPlanAgreesWithCan(t *testing.T) {
	allowed, denied := 0, 0
	for seed := int64(1); seed <= 12; seed++ {
		r := rand.New(rand.NewSource(seed))
		w, act := randWorld(r)
		eng := newEngine(t, w, clock.Fake(t0), nil)
		ctx := txCtx(user, epA)
		p, err := eng.Plan(ctx, act, "issue.read")
		if err != nil {
			t.Fatal(err)
		}
		n := 1000
		if seed == 1 {
			n = 10000
		}
		for i := 0; i < n; i++ {
			rw := randRow(r)
			d, err := eng.Can(ctx, act, "issue.read", rw.scope())
			if err != nil {
				t.Fatal(err)
			}
			if d.Allow {
				allowed++
			} else {
				denied++
			}
			if got := evalPlan(p, rw); got != d.Allow {
				t.Fatalf("seed %d row %+v: plan=%v can=%v (%s) terms=%+v", seed, rw, got, d.Allow, d.Reason, p.Terms())
			}
		}
	}
	if allowed < 1000 || denied < 1000 {
		t.Fatalf("degenerate matrices: %d allowed, %d denied", allowed, denied)
	}
	t.Logf("%d allowed, %d denied rows agree", allowed, denied)
}
