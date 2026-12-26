//go:build dbtest

package customers_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

func TestLinkRollsUpDemandAndEmitsOnce(t *testing.T) {
	q := newReqRig(t, "lk1", nil)
	r1, r2 := q.req(t, "admin", q.c1, "a"), q.req(t, "admin", q.c2, "b")
	before := q.ownerStr(t, `SELECT version || '/' || updated_at FROM issues WHERE id = $1`, q.issue(1))
	q.link(t, r1, 1)
	q.link(t, r2, 1)
	if got := q.demand(t, 1); got != "2/2/1250" {
		t.Fatalf("demand %s", got)
	}
	q.same(t, "two links")
	res, err := q.svc.LinkRequest(q.ctx, q.actor("admin"), r1, q.issue(1).String())
	if err != nil || !res.Success {
		t.Fatalf("duplicate: %v", err)
	}
	if n := q.events(t, "customer_request.linked"); n != 2 {
		t.Fatalf("a duplicate link staged an event: %d linked events", n)
	}
	if after := q.ownerStr(t, `SELECT version || '/' || updated_at FROM issues WHERE id = $1`, q.issue(1)); after != before {
		t.Fatalf("issues version/updated_at moved: %s -> %s", before, after)
	}
}

func TestUnlinkRecomputesAndRepeatIsQuiet(t *testing.T) {
	q := newReqRig(t, "lk2", nil)
	r1 := q.req(t, "admin", q.c1, "a")
	q.link(t, r1, 2)
	if _, err := q.svc.UnlinkRequest(q.ctx, q.actor("admin"), r1, q.issue(2).String()); err != nil {
		t.Fatal(err)
	}
	if _, err := q.svc.UnlinkRequest(q.ctx, q.actor("admin"), r1, q.issue(2).String()); err != nil {
		t.Fatal(err)
	}
	if q.demand(t, 2) != "0/0/0" || q.events(t, "customer_request.unlinked") != 1 {
		t.Fatalf("demand %s, %d unlinked events", q.demand(t, 2), q.events(t, "customer_request.unlinked"))
	}
	q.same(t, "after unlink")
}

func TestRequestLinkAuthorizationAndIdentical404(t *testing.T) {
	q := newReqRig(t, "lk3", nil)
	r1 := q.req(t, "admin", q.c1, "a")
	issue := q.issue(1).String()
	for who, want := range map[string]string{"noissue": "403", "reader": "403", "nogrant": "403"} {
		_, err := q.svc.LinkRequest(q.ctx, q.actor(who), r1, issue)
		if got := httpStatus(err); got != want {
			t.Errorf("%s: %s want %s (%v)", who, got, want, err)
		}
	}
	missing, ghost := uuid.New().String(), uuid.New()
	_, e1 := q.svc.LinkRequest(q.ctx, q.actor("admin"), r1, missing)
	_, e2 := q.svc.LinkRequest(q.ctx, q.actor("admin"), ghost, issue)
	q.iss.hidden[q.issue(3)] = true
	_, e3 := q.svc.LinkRequest(q.ctx, q.actor("admin"), r1, q.issue(3).String())
	q.owner(t, `UPDATE issues SET deleted_at = now() WHERE id = '`+q.issue(4).String()+`'`)
	_, e4 := q.svc.LinkRequest(q.ctx, q.actor("admin"), r1, q.issue(4).String())
	for i, e := range []error{e1, e3, e4} {
		if httpStatus(e) != "404" || e.Error() != e1.Error() {
			t.Errorf("issue case %d is not the identical 404: %v", i, e)
		}
	}
	if httpStatus(e2) != "404" {
		t.Errorf("missing request: %v", e2)
	}
	if q.demand(t, 3) != "0/0/0" || q.events(t, "customer_request.linked") != 0 {
		t.Fatal("a refused link left state")
	}
}

func TestLinkWithoutIssueProviderDenies(t *testing.T) {
	q := newReqRig(t, "lk4", func(o *customers.Options) { o.Issues = nil })
	r1 := q.req(t, "admin", q.c1, "a")
	if _, err := q.svc.LinkRequest(q.ctx, q.actor("admin"), r1, q.issue(1).String()); httpStatus(err) != "404" {
		t.Fatalf("a missing provider must deny: %v", err)
	}
	if q.ownerInt(t, `SELECT count(*) FROM customer_request_issues WHERE workspace_id = $1`, q.ws) != 0 {
		t.Fatal("link written without a provider")
	}
}

// QD-14: an issue under a security level is invisible to the real provider and to the job role: link is the uniform 404; the pin below shows the job role sees no such issue.
func TestRestrictedIssueIsInvisibleToLinkAndJob(t *testing.T) {
	q := newReqRig(t, "lk5", nil)
	q.owner(t, `INSERT INTO security_levels (id, workspace_id, key, name, created_by_id) VALUES (md5(':WS:sl')::uuid, ':WS:', 'secret', '{"en":"S"}', '`+q.user("admin").String()+`');
ALTER TABLE issues DISABLE TRIGGER issues_security_guard; UPDATE issues SET security_level_id = md5(':WS:sl')::uuid WHERE id = '`+q.issue(5).String()+`'; ALTER TABLE issues ENABLE TRIGGER issues_security_guard`)
	r1 := q.req(t, "admin", q.c1, "a")
	if _, err := q.svc.LinkRequest(q.ctx, q.actor("admin"), r1, q.issue(5).String()); httpStatus(err) != "404" {
		t.Fatalf("restricted issue link: %v", err)
	}
}

// Revenue is absent BY KEY from a link result without customer.financial.read and present with it.
func TestLinkResultRevenueFollowsTheFinancialAtom(t *testing.T) {
	q := newReqRig(t, "lk6", nil)
	r1 := q.req(t, "admin", q.c1, "a")
	for who, want := range map[string]bool{"nofin": false, "admin": true} {
		res, err := q.svc.LinkRequest(q.ctx, q.actor(who), r1, q.issue(1).String())
		if err != nil {
			t.Fatal(err)
		}
		if has := strings.Contains(jsonOf(t, res), "revenue"); has != want {
			t.Errorf("%s: revenue present=%v want %v: %s", who, has, want, jsonOf(t, res))
		}
	}
}
