//go:build dbtest

package customers_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// l1bStub stands in for the security-level provider that does not exist yet (lane A): it lets every issue through so the ranking can be tested.
type l1bStub struct{}

func (l1bStub) Layer() visibility.Layer       { return visibility.L1bSecurity }
func (l1bStub) Entities() []visibility.Entity { return []visibility.Entity{"issue", "comment"} }
func (l1bStub) Fragment(context.Context, db.Querier, visibility.Request, *authz.ActorSnapshot) (sqlb.Fragment, visibility.Meta, error) {
	return nil, visibility.Meta{Trivial: true}, nil
}

// topSvc is a second service over the same database with a composer that HAS an L1b provider (the stub).
func (q *reqRig) topSvc(t *testing.T) *customers.Service {
	t.Helper()
	az, ld := realAuth(q.ws, rqPpl)
	vis := visibility.NewComposerWith(az, visibility.Options{Clock: clock.System(), Snapshots: ld}, visibility.NewL1Teams(ld, nil), visibility.NewL1cOrg(nil),
		visibility.NewL2MemberType(nil, nil, nil), visibility.NewL3Permission(nil), l1bStub{})
	svc, err := customers.New(q.h, az, vis, q.rig.entFor(), customers.PgStore{}, uuid.New, customers.Options{Ring: q.ring})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func (q *reqRig) seedRanking(t *testing.T) {
	t.Helper()
	r1, r2, r3 := q.req(t, "admin", q.c1, "a"), q.req(t, "admin", q.c2, "b"), q.req(t, "admin", q.c1, "c")
	q.link(t, r1, 1)
	q.link(t, r2, 1)
	q.link(t, r1, 2)
	q.link(t, r3, 2)
	q.link(t, r2, 3)
}

func TestTopRequestedOrdersByEachKeyAndStripsRevenue(t *testing.T) {
	q := newReqRig(t, "tp1", nil)
	q.seedRanking(t)
	svc := q.topSvc(t)
	ids := func(by string, who string) (out []string, raw string) {
		res, err := svc.TopRequested(q.ctx, q.actor(who), customers.TopQuery{By: by})
		if err != nil {
			t.Fatalf("%s: %v", by, err)
		}
		for _, n := range res.Nodes {
			out = append(out, n.Identifier)
		}
		return out, jsonOf(t, res)
	}
	if got, _ := ids("customers", "nofin"); got[0] != "SUM-1" {
		t.Fatalf("most customers first: %v", got)
	}
	if got, _ := ids("requests", "nofin"); got[0] != "SUM-2" && got[0] != "SUM-1" {
		t.Fatalf("by requests: %v", got)
	}
	if got, _ := ids("revenue", "admin"); got[0] != "SUM-1" {
		t.Fatalf("by revenue: %v", got)
	}
	_, raw := ids("customers", "nofin")
	if strings.Contains(raw, "revenue") || strings.Contains(raw, "hidden_count") {
		t.Fatalf("revenue or hidden_count leaked: %s", raw)
	}
	_, raw = ids("customers", "admin")
	if !strings.Contains(raw, `"revenue":{"cents":1250,"currency":"USD"}`) || strings.Contains(raw, "hidden_count") {
		t.Fatalf("financial reader: %s", raw)
	}
	if _, err := svc.TopRequested(q.ctx, q.actor("nofin"), customers.TopQuery{By: "revenue"}); httpStatus(err) != "403" {
		t.Fatalf("revenue ordering without the atom: %v", err)
	}
	if _, err := svc.TopRequested(q.ctx, q.actor("nogrant"), customers.TopQuery{}); httpStatus(err) != "403" {
		t.Fatalf("no grant: %v", err)
	}
	if _, err := svc.TopRequested(q.ctx, q.actor("admin"), customers.TopQuery{By: "x"}); httpStatus(err) != "422" {
		t.Fatalf("bad by: %v", err)
	}
	if res, _ := svc.TopRequested(q.ctx, q.actor("admin"), customers.TopQuery{Limit: 1}); len(res.Nodes) != 1 {
		t.Fatal("limit")
	}
}

// Pin (as F14-U-05 linked_issue_count): with no L1b provider the issue composer fails closed and the ranking is EMPTY for every actor.
func TestTopRequestedFailsClosedWithoutTheSecurityLayerProvider(t *testing.T) {
	q := newReqRig(t, "tp2", nil)
	q.seedRanking(t)
	res, err := q.svc.TopRequested(q.ctx, q.actor("admin"), customers.TopQuery{})
	if err != nil || len(res.Nodes) != 0 {
		t.Fatalf("got %d nodes, %v", len(res.Nodes), err)
	}
	if strings.Contains(jsonOf(t, res), "hidden_count") {
		t.Fatal("hidden_count is absent at launch")
	}
}

// The visibility fragment is applied BEFORE the LIMIT: hiding the top issue (a stub that hides issue 1) still returns a full page of the rest.
func TestTopRequestedAppliesVisibilityBeforeTheLimit(t *testing.T) {
	q := newReqRig(t, "tp3", nil)
	q.seedRanking(t)
	q.owner(t, `UPDATE issues SET project_id = NULL`)
	az, ld := realAuth(q.ws, rqPpl)
	hide := hideStub{id: q.issue(1)}
	vis := visibility.NewComposerWith(az, visibility.Options{Clock: clock.System(), Snapshots: ld}, visibility.NewL1Teams(ld, nil), visibility.NewL1cOrg(nil),
		visibility.NewL2MemberType(nil, nil, nil), visibility.NewL3Permission(nil), hide)
	svc, err := customers.New(q.h, az, vis, q.rig.entFor(), customers.PgStore{}, uuid.New, customers.Options{Ring: q.ring})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.TopRequested(q.ctx, q.actor("admin"), customers.TopQuery{Limit: 2})
	if err != nil || len(res.Nodes) != 2 || res.Nodes[0].IssueID == q.issue(1) || res.Nodes[1].IssueID == q.issue(1) {
		t.Fatalf("%v %+v", err, res.Nodes)
	}
}

type hideStub struct{ id uuid.UUID }

func (hideStub) Layer() visibility.Layer       { return visibility.L1bSecurity }
func (hideStub) Entities() []visibility.Entity { return []visibility.Entity{"issue", "comment"} }
func (h hideStub) Fragment(_ context.Context, _ db.Querier, req visibility.Request, _ *authz.ActorSnapshot) (sqlb.Fragment, visibility.Meta, error) {
	return hideFrag{alias: req.Alias, id: h.id}, visibility.Meta{}, nil
}

type hideFrag struct {
	alias string
	id    uuid.UUID
}

func (f hideFrag) Write(b *sqlb.Builder) string { return f.alias + ".id <> " + b.Arg(f.id) }
