//go:build dbtest

package visibility

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// randCellAt is a deterministic allow cell on a project, used to push a member above 24 clauses (dbtest only: the untagged lint sees no user).
func randCellAt(i int) authz.Cell {
	return authz.Cell{Atom: "issue.read", Effect: "allow", ScopeType: "project", ScopeID: nid(7000 + i)}
}

func u16(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return [16]byte(id)
}

func load(t *testing.T, c *pgx.Conn, pop *popn) {
	t.Helper()
	ctx := context.Background()
	for _, tm := range pop.teams {
		must(t, c, "INSERT INTO teams (id, workspace_id, is_private) VALUES ($1,$2,$3)", u16(tm.id), u16(wsID), tm.private)
		for _, m := range tm.members {
			must(t, c, "INSERT INTO team_members VALUES ($1,$2,$3)", u16(wsID), u16(tm.id), u16(m))
		}
	}
	for _, x := range pop.rows {
		must(t, c, "INSERT INTO issues (id, workspace_id, team_id, project_id, customer_id, created_by_id, issue_type_id, status_category) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)",
			u16(x.id), u16(wsID), u16(x.team), u16(x.project), u16(x.customer), u16(x.createdBy), u16(x.issueType), x.status)
		for _, a := range x.assignees {
			must(t, c, "INSERT INTO issue_assignees VALUES ($1,$2,$3)", u16(wsID), u16(x.id), u16(a))
		}
		for _, l := range x.labels {
			must(t, c, "INSERT INTO issue_labels VALUES ($1,$2,$3)", u16(wsID), u16(x.id), u16(l))
		}
	}
	_ = ctx
}

func must(t *testing.T, c *pgx.Conn, sql string, args ...any) {
	t.Helper()
	if _, err := c.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func visibleIDs(t *testing.T, tx pgx.Tx, q db.Querier, c Composed, extra string) map[uuid.UUID]bool {
	t.Helper()
	sql, args := toSQL(t, c)
	rows, err := tx.Query(context.Background(), "SELECT i.id FROM issues i WHERE "+sql+extra, args...)
	if err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
	defer rows.Close()
	got := map[uuid.UUID]bool{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		got[id] = true
	}
	return got
}

func TestPGComposedAgreesWithCan(t *testing.T) {
	conn := startPG(t)
	pop := genPopulation(21, 60, 150, false)
	load(t, conn, pop)
	// one member with 30 cells takes the temp-table path
	var cells = pop.w.ws.Roles[0].Cells
	for i := 0; i < 30; i++ {
		cells = append(cells, randCellAt(i))
	}
	pop.w.ws.Roles[0].Cells = cells
	clk := clock.Fake(t0)
	eng := authzOf(t, pop.w, clk)
	comp := NewComposerWith(eng, Options{Clock: clk}, NewL1Teams(pop.w, nil), NewL1cOrg(nil), NewL2MemberType(nil, fakeFilter{}, fakeSrc("org")), NewL3Permission(nil), fakeL1b{})
	tx, err := conn.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	var q db.Querier = pgTx{tx}
	checked, shown, temp := 0, 0, 0
	for _, u := range pop.users {
		ctx := txCtx(q, u, epA)
		got, err := comp.Compose(ctx, q, Request{Actor: actorOf(u), Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List})
		if err != nil {
			t.Fatal(err)
		}
		if s, _ := toSQL(t, got); strings.Contains(s, "_vis_") {
			temp++
		}
		ids := visibleIDs(t, tx, q, got, " AND i.security_level_id IS NULL")
		vis := teamsOf(t, tx, u, pop)
		for _, x := range pop.rows {
			dec, _ := eng.Can(ctx, actorOf(u), "issue.read", x.scope())
			if want := dec.Allow && vis[x.team]; ids[x.id] != want {
				t.Fatalf("user %v row %v: sql=%v want=%v", u, x.id, ids[x.id], want)
			}
			checked++
			if ids[x.id] {
				shown++
			}
		}
	}
	t.Logf("%d decisions compared with Can on PostgreSQL, %d shown, %d members on the temp-table path", checked, shown, temp)
	if temp == 0 || shown == 0 || shown == checked {
		t.Fatal("population must exercise the temp-table path and both outcomes")
	}
}

// teamsOf runs the real teams query (the SQL of 01 4.4 as shipped) for the member.
func teamsOf(t *testing.T, tx pgx.Tx, u uuid.UUID, pop *popn) map[uuid.UUID]bool {
	t.Helper()
	snap := pop.w.actors[u]
	var assigned []string
	for _, a := range snap.Assignments {
		if a.ScopeType == "team" {
			assigned = append(assigned, a.ScopeID.String())
			for tm, n := range pop.w.ws.Teams {
				if n.InheritAccess && contains(n.Ancestors, a.ScopeID) {
					assigned = append(assigned, tm.String())
				}
			}
		}
	}
	tsql, targs := sqlb.Bind(teamsFrag(wsID, u, nil, assigned), 1)
	rows, err := tx.Query(context.Background(), tsql, targs...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[uuid.UUID]bool{}
	for rows.Next() {
		var id uuid.UUID
		var v bool
		if err := rows.Scan(&id, &v); err != nil {
			t.Fatal(err)
		}
		out[id] = v
	}
	return out
}
