//go:build dbtest

package visibility

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
)

func TestFixOwnOnlyDenyMatchesCan(t *testing.T) {
	conn := startPG(t)
	user, other := usr(3), usr(4)
	must(t, conn, "INSERT INTO teams (id,workspace_id,is_private) VALUES ($1,$2,false)", u16(tm0), u16(wsID))
	type row struct {
		name      string
		creator   uuid.UUID
		assignees []uuid.UUID
		status    string
	}
	rows := []row{
		{"unassigned by other", other, nil, "started"}, {"no creator, no assignee", uuid.Nil, nil, "started"},
		{"other, assigned to other", other, []uuid.UUID{other}, "started"}, {"own creator", user, nil, "started"},
		{"other, assigned to self", other, []uuid.UUID{user}, "started"}, {"no creator, assigned to other", uuid.Nil, []uuid.UUID{other}, "started"},
		{"null status", other, []uuid.UUID{other}, ""},
	}
	for _, mode := range []string{"own_only", "status_category_in"} {
		for i, r := range rows {
			id := nid(9300 + i)
			var st any
			if r.status != "" {
				st = r.status
			}
			must(t, conn, "INSERT INTO issues (id,workspace_id,team_id,created_by_id,status_category) VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING", u16(id), u16(wsID), u16(tm0), u16(r.creator), st)
			for _, a := range r.assignees {
				must(t, conn, "INSERT INTO issue_assignees SELECT $1,$2,$3 WHERE NOT EXISTS (SELECT 1 FROM issue_assignees WHERE issue_id=$2)", u16(wsID), u16(id), u16(a))
			}
		}
		w := newWorld(archetypes())
		cond := authz.Cond{Op: mode}
		if mode == "status_category_in" {
			cond.Values = []string{"started"}
		}
		addRoleCell(w, rRead, authz.Cell{Atom: "issue.read", Effect: "deny", ScopeType: "workspace", Conds: []authz.Cond{cond}})
		comp, eng := fixComposer(t, w)
		tx, q := fixTx(t, conn)
		ctx, a := txCtx(q, user, epA), arche("developer").actor()
		got, err := comp.Compose(ctx, q, issueReq(a))
		if err != nil {
			t.Fatal(err)
		}
		vis := visibleIDs(t, tx, q, got, "")
		for i, r := range rows {
			d, err := eng.Can(ctx, a, "issue.read", authz.Scope{TeamID: tm0, Attrs: authz.Attrs{CreatorID: r.creator, AssigneeIDs: r.assignees, StatusCategory: r.status}})
			if err != nil {
				t.Fatal(err)
			}
			if vis[nid(9300+i)] != d.Allow {
				t.Errorf("%s/%s: SQL shows %v, Can allows %v (%s)", mode, r.name, vis[nid(9300+i)], d.Allow, d.Reason)
			}
		}
	}
}
