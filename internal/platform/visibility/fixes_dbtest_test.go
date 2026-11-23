//go:build dbtest

package visibility

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func fixComposer(t *testing.T, w *world) (Composer, authz.Authorizer) {
	clk := clock.Fake(t0)
	eng := authzOf(t, w, clk)
	return NewComposerWith(eng, Options{Clock: clk}, NewL1Teams(w, nil), NewL1cOrg(nil), NewL2MemberType(nil, fakeFilter{}, fakeSrc("org")), NewL3Permission(nil), fakeL1b{}), eng
}

func fixTx(t *testing.T, conn *pgx.Conn) (pgx.Tx, db.Querier) {
	tx, err := conn.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx, pgTx{tx}
}

func issueReq(a reqctx.Actor) Request {
	return Request{Actor: a, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List}
}

func addRoleCell(w *world, role uuid.UUID, c authz.Cell) {
	for i := range w.ws.Roles {
		if w.ws.Roles[i].ID == role {
			w.ws.Roles[i].Cells = append(w.ws.Roles[i].Cells, c)
		}
	}
}

func sharedIssue(t *testing.T, conn *pgx.Conn, id, team uuid.UUID) {
	must(t, conn, "INSERT INTO issues (id,workspace_id,team_id,customer_id,reporter_id,visibility,region) VALUES ($1,$2,$3,$4,$5,'customer_shared','eu')",
		u16(id), u16(wsID), u16(team), u16(cust1), u16(usr(10)))
}

func TestFixGuestShareHonoursHideLabel(t *testing.T) {
	conn := startPG(t)
	guest := usr(11)
	must(t, conn, "INSERT INTO teams (id, workspace_id, is_private) VALUES ($1,$2,false)", u16(tm0), u16(wsID))
	hidden, plain, revoked, later := nid(9191), nid(9192), nid(9193), nid(9194)
	for _, id := range []uuid.UUID{hidden, plain, revoked, later} {
		sharedIssue(t, conn, id, tm0)
		must(t, conn, "INSERT INTO issue_shares VALUES ($1,$2,$3,NULL,NULL,NULL)", u16(wsID), u16(id), u16(guest))
	}
	must(t, conn, "UPDATE issue_shares SET revoked_at = now() WHERE issue_id = $1", u16(revoked))
	must(t, conn, "INSERT INTO issue_labels VALUES ($1,$2,$3)", u16(wsID), u16(hidden), u16(lblX))
	comp, _ := fixComposer(t, newWorld(archetypes()))
	tx, q := fixTx(t, conn)
	run := func() map[uuid.UUID]bool {
		got, err := comp.Compose(txCtx(q, guest, epA), q, issueReq(arche("guest").actor()))
		if err != nil {
			t.Fatal(err)
		}
		return visibleIDs(t, tx, q, got, "")
	}
	if v := run(); v[hidden] || v[revoked] || !v[plain] || !v[later] {
		t.Fatalf("hide label and revocation: %v", v)
	}
	must(t, conn, "INSERT INTO issue_labels VALUES ($1,$2,$3)", u16(wsID), u16(later), u16(lblX))
	if v := run(); v[later] || !v[plain] {
		t.Fatalf("a label added later hides the share: %v", v)
	}
	w, clk := newWorld(archetypes()), clock.Fake(t0)
	noSrc := NewComposerWith(authzOf(t, w, clk), Options{Clock: clk}, NewL1Teams(w, nil), NewL1cOrg(nil), NewL2MemberType(nil, fakeFilter{}, nil), NewL3Permission(nil), fakeL1b{})
	if _, err := noSrc.Compose(txCtx(q, guest, epA), q, issueReq(arche("guest").actor())); err == nil {
		t.Fatal("a guest without a settings source must fail closed")
	}
}

func TestFixViewAsKeepsAdminTeamRestriction(t *testing.T) {
	conn := startPG(t)
	customer, admin := usr(10), usr(3)
	must(t, conn, "INSERT INTO teams (id, workspace_id, is_private) VALUES ($1,$2,true)", u16(tm0), u16(wsID))
	must(t, conn, "INSERT INTO teams (id, workspace_id, is_private) VALUES ($1,$2,false)", u16(tm1), u16(wsID))
	priv, open := nid(9291), nid(9292)
	sharedIssue(t, conn, priv, tm0)
	sharedIssue(t, conn, open, tm1)
	comp, _ := fixComposer(t, newWorld(archetypes()))
	tx, q := fixTx(t, conn)
	a := arche("customer_org_mode").actor()
	a.ViewAsID, a.OnBehalfOf = nid(2222), admin
	got, err := comp.Compose(txCtx(q, customer, epA), q, issueReq(a))
	if err != nil {
		t.Fatal(err)
	}
	if v := visibleIDs(t, tx, q, got, ""); v[priv] || !v[open] {
		t.Fatalf("view-as customer must not see what the admin cannot: %v", v)
	}
	plain := arche("customer_org_mode").actor()
	got, err = comp.Compose(txCtx(q, customer, epA), q, issueReq(plain))
	if err != nil {
		t.Fatal(err)
	}
	if v := visibleIDs(t, tx, q, got, ""); !v[priv] || !v[open] {
		t.Fatalf("control: the customer itself sees both: %v", v)
	}
}

func TestFixCommentFollowsParentIssue(t *testing.T) {
	conn := startPG(t)
	user := usr(3)
	must(t, conn, "INSERT INTO teams (id,workspace_id,is_private) VALUES ($1,$2,false)", u16(tm0), u16(wsID))
	denied, shown := nid(9194), nid(9196)
	for _, id := range []uuid.UUID{denied, shown} {
		must(t, conn, "INSERT INTO issues (id,workspace_id,team_id,status_category) VALUES ($1,$2,$3,'started')", u16(id), u16(wsID), u16(tm0))
	}
	must(t, conn, "INSERT INTO issue_labels VALUES ($1,$2,$3)", u16(wsID), u16(denied), u16(lblX))
	ext, intl, ok := nid(9195), nid(9197), nid(9198)
	for _, c := range []struct {
		id, issue uuid.UUID
		vis       string
	}{{ext, denied, "external"}, {intl, denied, "internal"}, {ok, shown, "external"}} {
		must(t, conn, "INSERT INTO comments (id,workspace_id,issue_id,visibility) VALUES ($1,$2,$3,$4)", u16(c.id), u16(wsID), u16(c.issue), c.vis)
	}
	w := newWorld(archetypes())
	addRoleCell(w, rRead, authz.Cell{Atom: "comment.read.internal", Effect: "allow", ScopeType: "workspace"})
	addRoleCell(w, rRead, authz.Cell{Atom: "issue.read", Effect: "deny", ScopeType: "label", ScopeID: lblX})
	comp, _ := fixComposer(t, w)
	tx, q := fixTx(t, conn)
	ctx, a := txCtx(q, user, epA), arche("developer").actor()
	iss, err := comp.Compose(ctx, q, issueReq(a))
	if err != nil || visibleIDs(t, tx, q, iss, "")[denied] {
		t.Fatalf("setup: issue must be denied: %v", err)
	}
	for _, atom := range []string{"comment.read.external", "comment.read.internal"} {
		cp, err := comp.Compose(ctx, q, Request{Actor: a, Atom: atom, Entity: "comment", Alias: "c", Mode: List})
		if err != nil {
			t.Fatal(err)
		}
		sql, args := toSQL(t, cp)
		rows, err := tx.Query(ctx, "SELECT c.id FROM comments c WHERE "+sql, args...)
		if err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
		got := map[uuid.UUID]bool{}
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			got[id] = true
		}
		rows.Close()
		if got[ext] || got[intl] || !got[ok] {
			t.Errorf("%s: %v", atom, got)
		}
	}
}
