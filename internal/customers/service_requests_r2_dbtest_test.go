//go:build dbtest

package customers_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// hidingSvc is a service whose issue composer HIDES the given issue (an L1b stand-in), over the same database and personas.
func (q *reqRig) hidingSvc(t *testing.T, hide uuid.UUID) *customers.Service {
	t.Helper()
	az, ld := realAuth(q.ws, rqPpl)
	vis := visibility.NewComposerWith(az, visibility.Options{Clock: clock.System(), Snapshots: ld}, visibility.NewL1Teams(ld, nil), visibility.NewL1cOrg(nil),
		visibility.NewL2MemberType(nil, nil, nil), visibility.NewL3Permission(nil), hideStub{id: hide})
	svc, err := customers.New(q.h, az, vis, q.rig.entFor(), customers.PgStore{}, uuid.New, customers.Options{Ring: q.ring, Issues: q.iss, Demand: q.pub})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// F2: the issue_id and unlinked filters never reveal a link to an issue the actor cannot see.
func TestListFiltersNeverRevealLinksToHiddenIssues(t *testing.T) {
	q := newReqRig(t, "r2a", nil)
	r1, r2 := q.req(t, "admin", q.c1, "a"), q.req(t, "admin", q.c1, "b")
	q.link(t, r1, 1)
	q.link(t, r2, 2)
	svc := q.hidingSvc(t, q.issue(1))
	hid := q.issue(1)
	res, err := svc.ListRequests(q.ctx, q.actor("admin"), customers.RequestListQuery{IssueID: &hid})
	if err != nil || len(res.Nodes) != 0 {
		t.Fatalf("issue_id of a hidden issue returned %d requests (%v)", len(res.Nodes), err)
	}
	un, err := svc.ListRequests(q.ctx, q.actor("admin"), customers.RequestListQuery{Unlinked: true})
	if err != nil {
		t.Fatal(err)
	}
	var ids []uuid.UUID
	for _, n := range un.Nodes {
		ids = append(ids, n.ID)
	}
	if len(ids) != 1 || ids[0] != r1 {
		t.Fatalf("unlinked must treat a link to a hidden issue as no link: got %v, want only %s (r2 has a VISIBLE link)", ids, r1)
	}
	vis := q.issue(2)
	if res, _ = svc.ListRequests(q.ctx, q.actor("admin"), customers.RequestListQuery{IssueID: &vis}); len(res.Nodes) != 1 {
		t.Fatalf("a visible issue_id filter returns its request: %d", len(res.Nodes))
	}
}

// F15: top-requested aggregates cover all customers, so a customer-SCOPED read grant is refused (403); a workspace grant works.
func TestTopRequestedRefusesAScopedReadGrant(t *testing.T) {
	q := newReqRig(t, "r2b", nil)
	q.seedRanking(t)
	svc := q.scopedSvc(t, "scoped", q.c1)
	if _, err := svc.TopRequested(q.ctx, q.actor("scoped"), customers.TopQuery{}); httpStatus(err) != "403" {
		t.Fatalf("scoped read grant: %v", err)
	}
	if _, err := q.topSvc(t).TopRequested(q.ctx, q.actor("admin"), customers.TopQuery{}); err != nil {
		t.Fatal(err)
	}
}

// F13: the per-issue demand view: counters, customers (name, tier, request count) and the readable requests; revenue and arr_base only with the financial atom;
// a hidden issue is the uniform 404; a scoped read grant is refused (the counters aggregate all customers).
func TestGetIssueDemandKeysGatingAndVisibility(t *testing.T) {
	q := newReqRig(t, "r2c", nil)
	q.link(t, q.req(t, "admin", q.c1, "a"), 1)
	q.link(t, q.req(t, "admin", q.c2, "b"), 1)
	svc := q.topSvc(t)
	nofin, err := svc.GetIssueDemand(q.ctx, q.actor("nofin"), q.issue(1).String())
	if err != nil {
		t.Fatal(err)
	}
	raw := jsonOf(t, nofin)
	if strings.Contains(raw, "revenue") || strings.Contains(raw, "arr_base") || !strings.Contains(raw, `"request_count":2`) || !strings.Contains(raw, `"customer_count":2`) || !strings.Contains(raw, "Acme") {
		t.Fatalf("no-financial view: %s", raw)
	}
	fin, err := svc.GetIssueDemand(q.ctx, q.actor("admin"), q.issue(1).String())
	if err != nil || !strings.Contains(jsonOf(t, fin), `"revenue":{"cents":1250`) || !strings.Contains(jsonOf(t, fin), `"arr_base":{"cents":1000`) {
		t.Fatalf("financial view: %v %s", err, jsonOf(t, fin))
	}
	if _, err = q.hidingSvc(t, q.issue(1)).GetIssueDemand(q.ctx, q.actor("admin"), q.issue(1).String()); httpStatus(err) != "404" {
		t.Fatalf("hidden issue: %v", err)
	}
	if _, err = q.svc.GetIssueDemand(q.ctx, q.actor("admin"), q.issue(1).String()); httpStatus(err) != "404" {
		t.Fatalf("no L1b provider fails closed: %v", err)
	}
	if _, err = q.scopedSvc(t, "scoped", q.c1).GetIssueDemand(q.ctx, q.actor("scoped"), q.issue(1).String()); httpStatus(err) != "403" {
		t.Fatalf("scoped: %v", err)
	}
	if _, err = svc.GetIssueDemand(q.ctx, q.actor("nogrant"), q.issue(1).String()); httpStatus(err) != "403" {
		t.Fatalf("no grant: %v", err)
	}
}
