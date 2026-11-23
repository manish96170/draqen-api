package visibility

import (
	"math/rand"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

type row struct {
	id                      uuid.UUID
	team, project, customer uuid.UUID
	createdBy, issueType    uuid.UUID
	assignees, labels       []uuid.UUID
	status                  string
}

type popn struct {
	w     *world
	teams []team
	users []uuid.UUID
	rows  []row
}

var (
	gTeams    = []uuid.UUID{tm0, tm1, tm2, tm3, nid(34), nid(35)}
	gProjects = []uuid.UUID{nid(41), nid(42), nid(43)}
	gCusts    = []uuid.UUID{cust1, nid(52)}
	gTypes    = []uuid.UUID{nid(91), nid(92)}
	gLabels   = []uuid.UUID{lblX, nid(62)}
	gStatus   = []string{"unstarted", "started", "done"}
)

func pick(r *rand.Rand, xs []uuid.UUID) uuid.UUID { return xs[r.Intn(len(xs))] }

func randCell(r *rand.Rand) authz.Cell {
	c := authz.Cell{Atom: "issue.read", Effect: []string{"allow", "allow", "deny"}[r.Intn(3)]}
	switch r.Intn(6) {
	case 0:
		c.ScopeType = "workspace"
	case 1:
		c.ScopeType, c.ScopeID = "team", pick(r, gTeams)
	case 2:
		c.ScopeType, c.ScopeID = "project", pick(r, gProjects)
	case 3:
		c.ScopeType, c.ScopeID = "issue_type", pick(r, gTypes)
	case 4:
		c.ScopeType, c.ScopeID = "customer", pick(r, gCusts)
	default:
		c.ScopeType, c.ScopeID = "label", pick(r, gLabels)
	}
	for _, k := range []authz.Cond{{Op: "own_only"}, {Op: "same_customer"}, {Op: "status_category_in", Values: gStatus[:1+r.Intn(2)]}} {
		if r.Intn(5) == 0 {
			c.Conds = append(c.Conds, k)
		}
	}
	return c
}

// genPopulation builds users with random roles, assignments, team memberships and rows from a seed.
func genPopulation(seed int64, nUsers, nRows int, noCustomer bool) *popn {
	r := rand.New(rand.NewSource(seed))
	p := &popn{w: newWorld(nil)}
	p.w.ws.Roles = nil
	p.w.ws.Teams = map[uuid.UUID]authz.TeamNode{tm1: {Ancestors: []uuid.UUID{tm0}, InheritAccess: true}, nid(35): {Ancestors: []uuid.UUID{nid(34)}, InheritAccess: r.Intn(2) == 0}}
	for i := 0; i < nUsers; i++ {
		u := usr(1000 + i)
		p.users = append(p.users, u)
		var cells []authz.Cell
		for j := r.Intn(4); j >= 0; j-- {
			cells = append(cells, randCell(r))
		}
		rid := nid(2000 + i)
		p.w.ws.Roles = append(p.w.ws.Roles, authz.Role{ID: rid, MemberType: "internal", Cells: cells})
		s := &authz.ActorSnapshot{WorkspaceID: wsID, UserID: u, Epochs: epA, Status: "active", UserStatus: "active", MemberType: "internal", BaseRoleID: rid, CustomerID: pick(r, gCusts)}
		if noCustomer {
			s.CustomerID = uuid.Nil
		}
		if r.Intn(3) == 0 {
			s.Assignments = append(s.Assignments, authz.Assignment{ID: nid(3000 + i), RoleID: rid, ScopeType: "team", ScopeID: pick(r, gTeams), Source: "direct"})
		}
		p.w.actors[u], p.w.epochs[u] = s, epA
	}
	for _, id := range gTeams {
		t := team{id: id, private: r.Intn(3) == 0}
		for _, u := range p.users {
			if r.Intn(8) == 0 {
				t.members = append(t.members, u)
			}
		}
		p.teams = append(p.teams, t)
	}
	for i := 0; i < nRows; i++ {
		x := row{id: nid(8000 + i), team: pick(r, gTeams), project: pick(r, gProjects), customer: pick(r, append(gCusts, uuid.Nil)),
			createdBy: pick(r, p.users), issueType: pick(r, gTypes), status: gStatus[r.Intn(3)]}
		for _, u := range p.users[:6] {
			if r.Intn(4) == 0 {
				x.assignees = append(x.assignees, u)
			}
		}
		if len(x.assignees) == 0 {
			x.assignees = []uuid.UUID{p.users[0]}
		}
		for _, l := range gLabels {
			if r.Intn(3) == 0 {
				x.labels = append(x.labels, l)
			}
		}
		p.rows = append(p.rows, x)
	}
	return p
}

func (x row) scope() authz.Scope {
	return authz.Scope{TeamID: x.team, ProjectID: x.project, IssueTypeID: x.issueType, CustomerID: x.customer, LabelIDs: x.labels,
		Attrs: authz.Attrs{CreatorID: x.createdBy, CustomerID: x.customer, AssigneeIDs: x.assignees, StatusCategory: x.status}}
}

func actorOf(u uuid.UUID) reqctx.Actor {
	return reqctx.Actor{WorkspaceID: wsID, UserID: u, MemberType: "internal", ActorType: "user", ActorID: u}
}

// randCellAt is a deterministic allow cell on a project, used to push a member above 24 clauses.
func randCellAt(i int) authz.Cell {
	return authz.Cell{Atom: "issue.read", Effect: "allow", ScopeType: "project", ScopeID: nid(7000 + i)}
}
