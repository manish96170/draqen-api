//go:build dbtest

package customers_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// P1-2 (a fix to MERGED F14-U-04 code): a workspace financial allow plus a customer-specific financial deny must not make the list project the denied customer's
// financial fields, and financial ordering is 403 unless the financial plan is provably unrestricted.
func TestCustomerListFinancialFieldsFollowThePerRowDecision(t *testing.T) {
	q := newReqRig(t, "f1", nil)
	f, r := customers.AtomFinancialRead, customers.AtomRequestRead
	_ = r
	for name, cells := range map[string][]authz.Cell{
		"workspace allow + customer deny": {cRead, cFinR, denyScoped(f, q.c2)},
		"customer allow only":             {cRead, scoped(f, q.c1)},
		"two customer allows":             {cRead, scoped(f, q.c1), scoped(f, q.c2)},
	} {
		tag := "fin" + itoaT(len(name))
		svc := q.cellsSvc(t, tag, cells)
		res, err := svc.List(q.ctx, q.actor(tag), customers.ListQuery{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, n := range res.Nodes {
			raw := jsonOf(t, n)
			has := strings.Contains(raw, `"arr_base"`)
			allowed := svc.CanFinancialForTest(q.ctx, q.actor(tag), n.ID())
			if has != allowed {
				t.Errorf("%s: customer %s financial projection present=%v, per-row decision=%v", name, n.Slug(), has, allowed)
			}
		}
		if _, err = svc.List(q.ctx, q.actor(tag), customers.ListQuery{OrderBy: "arr_base_cents"}); httpStatus(err) != "403" {
			t.Errorf("%s: financial ordering must be 403, got %v", name, err)
		}
	}
	svc := q.cellsSvc(t, "finall", []authz.Cell{cRead, cFinR})
	if _, err := svc.List(q.ctx, q.actor("finall"), customers.ListQuery{OrderBy: "arr_base_cents"}); err != nil {
		t.Fatalf("an unrestricted financial reader may order: %v", err)
	}
}

// P1-1: the demand block of a link or unlink response is withheld unless the request-read plan is provably unrestricted; the link itself still succeeds.
func TestLinkAndUnlinkResponsesGateTheDemandBlock(t *testing.T) {
	q := newReqRig(t, "f2", nil)
	r := q.req(t, "admin", q.c1, "a")
	rd := customers.AtomRequestRead
	cells := []authz.Cell{cRead, cRLink, cIssUp, cIss, cReq, denyScoped(rd, q.c2)} // a workspace read allow with a customer deny: restricted
	svc := q.personasSvc(t, map[string][]authz.Cell{"lk": cells}, true)
	res, err := svc.LinkRequest(q.ctx, q.actor("lk"), r, q.issue(1).String())
	if err != nil {
		t.Fatal(err)
	}
	if raw := jsonOf(t, res); strings.Contains(raw, "request_count") || strings.Contains(raw, "customer_count") {
		t.Errorf("link response carries aggregate counts to a restricted reader: %s", raw)
	}
	res, err = svc.UnlinkRequest(q.ctx, q.actor("lk"), r, q.issue(1).String())
	if err != nil {
		t.Fatal(err)
	}
	if raw := jsonOf(t, res); strings.Contains(raw, "request_count") {
		t.Errorf("unlink response carries aggregate counts to a restricted reader: %s", raw)
	}
	ok, err := q.svc.LinkRequest(q.ctx, q.actor("admin"), r, q.issue(1).String())
	if err != nil || !strings.Contains(jsonOf(t, ok), `"request_count":1`) {
		t.Fatalf("an unrestricted reader keeps the counts: %v %s", err, jsonOf(t, ok))
	}
}

// P2-1: an update of a request outside the actor's read scope is the uniform 404 (like a missing one); 403 only for a request the actor can READ but not edit.
func TestUpdateOfAnOutOfScopeRequestIsTheUniform404(t *testing.T) {
	q := newReqRig(t, "f3", nil)
	foreign := q.req(t, "admin", q.c2, "theirs")
	mine := q.req(t, "admin", q.c1, "mine")
	title := "x"
	cells := []authz.Cell{cRead, scoped(customers.AtomRequestRead, q.c1), scoped(customers.AtomRequestEdit, q.c1)}
	svc := q.cellsSvc(t, "edscope", cells)
	_, e1 := svc.UpdateRequest(q.ctx, q.actor("edscope"), customers.RequestUpdate{ID: foreign, Title: customers.Some(&title)})
	_, e2 := svc.UpdateRequest(q.ctx, q.actor("edscope"), customers.RequestUpdate{ID: uuid.New(), Title: customers.Some(&title)})
	if httpStatus(e1) != "404" || httpStatus(e2) != "404" || e1.Error() != e2.Error() {
		t.Fatalf("out of scope %v, missing %v: want the identical 404", e1, e2)
	}
	ro := q.cellsSvc(t, "readonly", []authz.Cell{cRead, cReq})
	if _, err := ro.UpdateRequest(q.ctx, q.actor("readonly"), customers.RequestUpdate{ID: mine, Title: customers.Some(&title)}); httpStatus(err) != "403" {
		t.Fatalf("a reader without edit: %v", err)
	}
}

// P2-2: the minimal write response of update and restore carries ONLY id and version; create also returns customer_id (the creator named it).
func TestMinimalWriteResponsesCarryOnlyWhatTheCallerNamed(t *testing.T) {
	q := newReqRig(t, "f4", nil)
	cr, err := q.svc.CreateRequest(q.ctx, q.actor("writer"), customers.RequestCreate{CustomerRef: q.c1.String(), Body: q.body("b")})
	if err != nil {
		t.Fatal(err)
	}
	if raw := jsonOf(t, cr); !strings.Contains(raw, "customer_id") || strings.Contains(raw, `"source"`) || strings.Contains(raw, `"state"`) || strings.Contains(raw, "created_at") {
		t.Errorf("create minimal view: %s", raw)
	}
	title := "t"
	up, err := q.svc.UpdateRequest(q.ctx, q.actor("writer"), customers.RequestUpdate{ID: cr.ID, Title: customers.Some(&title)})
	if err != nil {
		t.Fatal(err)
	}
	if err = q.svc.DeleteRequest(q.ctx, q.actor("writer"), cr.ID); err != nil {
		t.Fatal(err)
	}
	rs, err := q.svc.RestoreRequest(q.ctx, q.actor("writer"), cr.ID)
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]customers.Request{"update": up, "restore": rs} {
		var m map[string]any
		_ = jsonUnmarshal(jsonOf(t, v), &m)
		if len(m) != 2 || m["id"] == nil || m["version"] == nil {
			t.Errorf("%s minimal view must be exactly {id, version}: %s", name, jsonOf(t, v))
		}
	}
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }
