//go:build dbtest

package customers_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// I1: the per-issue demand view lists customers (id, name, tier): it needs an unrestricted customer.read plan as well as an unrestricted request-read plan.
func TestIssueDemandNeedsAnUnrestrictedCustomerReadPlanToo(t *testing.T) {
	q := newReqRig(t, "g1", nil)
	q.link(t, q.req(t, "admin", q.c1, "a"), 1)
	q.link(t, q.req(t, "admin", q.c2, "b"), 1)
	svc := q.personasSvc(t, map[string][]authz.Cell{
		"cdeny": {cRead, cReq, cIss, denyScoped(customers.AtomRead, q.c2)}, // workspace allows, one customer.read deny
		"full":  {cRead, cReq, cIss},
	}, true)
	if _, err := svc.GetIssueDemand(q.ctx, q.actor("cdeny"), q.issue(1).String()); httpStatus(err) != "403" {
		t.Fatalf("a customer.read deny must refuse the per-issue view: %v", err)
	}
	res, err := svc.GetIssueDemand(q.ctx, q.actor("full"), q.issue(1).String())
	if err != nil || !strings.Contains(jsonOf(t, res), "Beta") {
		t.Fatalf("an unrestricted reader gets the full view: %v", err)
	}
}

// activityOf returns the data of the first customer_request.<kind> node of the customer's feed.
func (q *reqRig) feed(t *testing.T) {
	t.Helper()
	// the outbox consumer that writes customer_events is a separate unit: the rows are copied from the staged envelopes
	q.owner(t, `INSERT INTO customer_events (id, workspace_id, customer_id, event_type, actor_type, payload)
SELECT gen_random_uuid(), workspace_id, (envelope->'scope'->>'customer_id')::uuid, type, 'user', envelope->'payload' FROM outbox
WHERE workspace_id = ':WS:' AND type IN ('customer_request.linked', 'customer_request.unlinked') AND envelope->'scope'->>'customer_id' IS NOT NULL`)
}

func (q *reqRig) activityData(t *testing.T, svc *customers.Service, tag string, c uuid.UUID, typ string) string {
	t.Helper()
	q.feed(t)
	p, err := svc.Activity(q.ctx, q.actor(tag), customers.ActivityQuery{Ref: c.String()})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range p.Nodes {
		if n.Type == typ {
			return string(n.Data)
		}
	}
	t.Fatalf("no %s node", typ)
	return ""
}

// I2: the feed drops the issue-wide demand_count of a link event unless the actor holds an UNRESTRICTED request-read plan (it counts denied customers too).
func TestActivityDropsDemandCountForARestrictedReader(t *testing.T) {
	q := newReqRig(t, "g2", nil)
	q.link(t, q.req(t, "admin", q.c1, "a"), 1)
	q.link(t, q.req(t, "admin", q.c2, "b"), 1)
	svc := q.personasSvc(t, map[string][]authz.Cell{
		"scopedA": {cRead, cIss, scoped(customers.AtomRequestRead, q.c1)},
		"full":    {cRead, cReq, cIss},
	}, true)
	if got := q.activityData(t, svc, "scopedA", q.c1, "customer_request.linked"); strings.Contains(got, "demand_count") {
		t.Errorf("a customer-scoped reader sees the issue-wide count: %s", got)
	}
	if got := q.activityData(t, svc, "full", q.c1, "customer_request.linked"); !strings.Contains(got, "demand_count") {
		t.Errorf("an unrestricted reader keeps demand_count: %s", got)
	}
}

// I3: the feed drops the issue id of a link event unless the actor can read that issue; without an issue provider it is dropped too. The event itself stays.
func TestActivityDropsTheIssueIDOfAnInvisibleIssue(t *testing.T) {
	q := newReqRig(t, "g3", nil)
	q.link(t, q.req(t, "admin", q.c1, "a"), 1)
	q.link(t, q.req(t, "admin", q.c1, "b"), 2)
	svc := q.hidingPersonaSvc(t, map[string][]authz.Cell{"full": {cRead, cReq, cIss}}, q.issue(2)) // the composed issue.read predicate hides issue 2
	q.feed(t)
	p, err := svc.Activity(q.ctx, q.actor("full"), customers.ActivityQuery{Ref: q.c1.String()})
	if err != nil {
		t.Fatal(err)
	}
	linked, visible, hidden := 0, 0, 0
	for _, n := range p.Nodes {
		if n.Type != "customer_request.linked" {
			continue
		}
		linked++
		switch {
		case strings.Contains(string(n.Data), q.issue(1).String()):
			visible++
		case strings.Contains(string(n.Data), q.issue(2).String()):
			hidden++
		}
	}
	if linked != 2 || visible != 1 || hidden != 0 {
		t.Fatalf("%d link events, %d name the visible issue, %d name the invisible one", linked, visible, hidden)
	}
	// the default rig composer has NO L1b provider: the issue decision fails closed and the ids are dropped
	p, err = q.svc.Activity(q.ctx, q.actor("admin"), customers.ActivityQuery{Ref: q.c1.String()})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range p.Nodes {
		if strings.Contains(string(n.Data), q.issue(1).String()) {
			t.Fatalf("without the issue-read provider the issue id must be dropped: %s", n.Data)
		}
	}
}

// pin: an edit on a foreign request the actor has NO read grant for is the uniform 404; the own-only edit grant cannot be proven without the creator, so it never
// turns that 404 into a 403.
func TestForeignRequestWithoutReadIsA404EvenWithAnOwnOnlyEditGrant(t *testing.T) {
	q := newReqRig(t, "g4", nil)
	foreign := q.req(t, "admin", q.c1, "theirs")
	svc := q.personasSvc(t, map[string][]authz.Cell{"own": {cRead, ownCell(customers.AtomRequestEdit)}}, true)
	title := "x"
	if _, err := svc.UpdateRequest(q.ctx, q.actor("own"), customers.RequestUpdate{ID: foreign, Title: customers.Some(&title)}); httpStatus(err) != "404" {
		t.Fatalf("got %v", err)
	}
}
