//go:build dbtest

package visibility

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestPGCustomerAndGuestArms(t *testing.T) {
	conn := startPG(t)
	c2, cu, gu := nid(52), usr(10), usr(11)
	seedCustomerIssues(t, conn, c2, cu, gu)
	w := newWorld(archetypes())
	w.actors[gu] = &authz.ActorSnapshot{WorkspaceID: wsID, UserID: gu, Epochs: epA, Status: "active", UserStatus: "active", MemberType: "guest", BaseRoleID: rGuest}
	w.epochs[gu] = epA
	clk := clock.Fake(t0)
	comp := NewComposerWith(authzOf(t, w, clk), Options{Clock: clk}, NewL1Teams(w, nil), NewL1cOrg(nil), NewL2MemberType(nil, fakeFilter{}, fakeSrc("org")), NewL3Permission(nil), fakeL1b{})
	tx, _ := conn.Begin(context.Background())
	defer tx.Rollback(context.Background())
	var q db.Querier = pgTx{tx}
	for name, tc := range map[string]struct {
		a    archetype
		want []int
	}{
		"customer org mode": {arche("customer_org_mode"), []int{1, 5, 12}},
		"guest":             {archetype{n: 11, base: rGuest, mt: "guest"}, []int{11}},
	} {
		got, err := comp.Compose(txCtx(q, usr(tc.a.n), epA), q, Request{Actor: tc.a.actor(), Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List})
		if err != nil {
			t.Fatal(err)
		}
		ids := visibleIDs(t, tx, q, got, "")
		want := map[uuid.UUID]bool{}
		for _, n := range tc.want {
			want[nid(9000+n)] = true
		}
		if len(ids) != len(want) {
			t.Errorf("%s: got %d rows, want %v", name, len(ids), tc.want)
		}
		for id := range want {
			if !ids[id] {
				t.Errorf("%s: missing %v", name, id)
			}
		}
	}
}

func TestPGExplainUsesTheIndexes(t *testing.T) {
	conn := startPG(t)
	must(t, conn, `INSERT INTO teams SELECT ('00000000-0000-0000-0000-'||lpad((30+g)::text,12,'0'))::uuid, $1::uuid, g >= 2 FROM generate_series(0,39) g`, wsID.String())
	must(t, conn, `INSERT INTO issues (id, workspace_id, team_id, created_by_id, status_category, updated_at)
	  SELECT gen_random_uuid(), $1::uuid, ('00000000-0000-0000-0000-'||lpad((30+(n%40))::text,12,'0'))::uuid, gen_random_uuid(), 'started', now() - n * interval '1 second'
	  FROM generate_series(1,200000) n`, wsID.String())
	must(t, conn, "ANALYZE")
	w := newWorld(archetypes())
	clk := clock.Fake(t0)
	comp := NewComposerWith(authzOf(t, w, clk), Options{Clock: clk}, NewL1Teams(w, nil), NewL1cOrg(nil), NewL2MemberType(nil, fakeFilter{}, fakeSrc("org")), NewL3Permission(nil), fakeL1b{})
	tx, _ := conn.Begin(context.Background())
	defer tx.Rollback(context.Background())
	var q db.Querier = pgTx{tx}
	a := arche("developer")
	for name, pin := range map[string]uuid.UUID{"effective team set": uuid.Nil, "pinned team": tm0} {
		got, err := comp.Compose(txCtx(q, usr(a.n), epA), q, Request{Actor: a.actor(), Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List, PinTeam: pin})
		if err != nil {
			t.Fatal(err)
		}
		sql, args := toSQL(t, got)
		rows, err := tx.Query(context.Background(), "EXPLAIN (ANALYZE, COSTS OFF, TIMING OFF) SELECT i.id FROM issues i WHERE "+sql+" AND i.security_level_id IS NULL ORDER BY i.updated_at DESC, i.id DESC LIMIT 50", args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var l string
			_ = rows.Scan(&l)
			plan = append(plan, l)
		}
		rows.Close()
		text := strings.Join(plan, "\n")
		t.Logf("%s:\n%s", name, text)
		if !strings.Contains(text, "ix_issues_ws_team") || strings.Contains(text, "Seq Scan on issues") {
			t.Errorf("%s: expected the (workspace_id, team_id, ...) index and no sequential scan", name)
		}
	}
}

func seedCustomerIssues(t *testing.T, conn *pgx.Conn, c2, cu, gu uuid.UUID) {
	t.Helper()
	other := usr(50)
	type is struct {
		n                         int
		vis, region               string
		cust, reporter            uuid.UUID
		archived, hidden, shared  bool
		revoked, expired, toGuest bool
	}
	issues := []is{
		{n: 1, vis: "customer_shared", region: "eu", cust: cust1, reporter: other},
		{n: 2, vis: "customer_shared", region: "us", cust: cust1, reporter: other},
		{n: 3, vis: "customer_shared", region: "eu", cust: c2, reporter: other},
		{n: 4, vis: "internal", region: "eu", cust: cust1, reporter: other},
		{n: 5, vis: "internal", region: "us", cust: c2, reporter: other, shared: true},
		{n: 6, vis: "customer_shared", region: "eu", cust: cust1, reporter: other, hidden: true},
		{n: 7, vis: "internal", region: "eu", cust: c2, reporter: other, shared: true, hidden: true},
		{n: 8, vis: "internal", region: "eu", cust: c2, reporter: other, shared: true, revoked: true},
		{n: 9, vis: "internal", region: "eu", cust: c2, reporter: other, shared: true, expired: true},
		{n: 10, vis: "customer_shared", region: "eu", cust: cust1, reporter: other, archived: true},
		{n: 11, vis: "internal", region: "eu", cust: c2, reporter: other, shared: true, toGuest: true},
		{n: 12, vis: "customer_shared", region: "eu", cust: cust1, reporter: gu},
	}
	for _, x := range issues {
		must(t, conn, "INSERT INTO issues (id, workspace_id, team_id, customer_id, reporter_id, visibility, region, archived_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)",
			u16(nid(9000+x.n)), u16(wsID), u16(tm0), u16(x.cust), u16(x.reporter), x.vis, x.region, map[bool]any{true: t0, false: nil}[x.archived])
		if x.hidden {
			must(t, conn, "INSERT INTO issue_labels VALUES ($1,$2,$3)", u16(wsID), u16(nid(9000+x.n)), u16(lblX))
		}
		if x.shared {
			who := cu
			if x.toGuest {
				who = gu
			}
			var rev, exp any
			if x.revoked {
				rev = t0
			}
			if x.expired {
				exp = t0.Add(-time.Hour)
			}
			must(t, conn, "INSERT INTO issue_shares VALUES ($1,$2,$3,NULL,$4,$5)", u16(wsID), u16(nid(9000+x.n)), u16(who), rev, exp)
		}
	}
}
