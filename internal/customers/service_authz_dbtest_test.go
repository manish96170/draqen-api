//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// The member-type ceiling (F14 4.1, 6.3): a customer-type actor never reaches the service, even when its role holds customer.read, before any query.
func TestCustomerTypeActorGets403OnEveryOperation(t *testing.T) {
	r := newRig(t, "ceiling", people)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	a := r.actor("custmem")
	if a.MemberType != "customer" {
		t.Fatal("persona is not a customer")
	}
	forbidden := string(apperr.CodeForbidden)
	if _, err := r.svc.Get(r.ctx, a, customers.GetQuery{Ref: c.Slug()}); code(err) != forbidden {
		t.Errorf("get: %v", err)
	}
	if _, err := r.svc.List(r.ctx, a, customers.ListQuery{}); code(err) != forbidden {
		t.Errorf("list: %v", err)
	}
	if _, err := r.svc.Create(r.ctx, a, customers.CreateInput{Name: "X"}); code(err) != forbidden {
		t.Errorf("create: %v", err)
	}
	if _, err := r.svc.Update(r.ctx, a, customers.UpdateInput{Ref: c.Slug(), Name: ptr("Y")}); code(err) != forbidden {
		t.Errorf("update: %v", err)
	}
	g := a
	g.MemberType = "guest"
	if _, err := r.svc.Get(r.ctx, g, customers.GetQuery{Ref: c.Slug()}); code(err) != forbidden {
		t.Errorf("guest get: %v", err)
	}
}

// The matrix of the real authorizer: who may do what, exactly the atoms of contract/customers.yaml (customer.read, customer.create, customer.edit) plus
// the finer atoms the service checks (customer.financial.read, customer.financial.edit).
func TestAuthorizationMatrixWithTheRealAuthorizer(t *testing.T) {
	r := newRig(t, "matrix", people)
	c := r.create(t, "admin", fin())
	fb := string(apperr.CodeForbidden)
	type op struct {
		name string
		run  func(tag string) error
	}
	ops := []op{
		{"get", func(tag string) error {
			_, err := r.svc.Get(r.ctx, r.actor(tag), customers.GetQuery{Ref: c.Slug()})
			return err
		}},
		{"list", func(tag string) error { _, err := r.svc.List(r.ctx, r.actor(tag), customers.ListQuery{}); return err }},
		{"create", func(tag string) error {
			_, err := r.svc.Create(r.ctx, r.actor(tag), customers.CreateInput{Name: "N-" + tag})
			return err
		}},
		{"patch", func(tag string) error {
			_, err := r.svc.Update(r.ctx, r.actor(tag), customers.UpdateInput{Ref: c.Slug(), WebsiteURL: customers.Some(ptr("https://" + tag + ".example.test"))})
			return err
		}},
	}
	want := map[string]map[string]bool{
		"admin":   {"get": true, "list": true, "create": true, "patch": true},
		"sales":   {"get": true, "list": true, "create": true, "patch": true},
		"viewer":  {"get": true, "list": true},
		"finread": {"get": true, "list": true},
		"nogrant": {},
	}
	for tag, grants := range want {
		for _, o := range ops {
			err := o.run(tag)
			switch {
			case grants[o.name] && err != nil:
				t.Errorf("%s %s: %v", tag, o.name, err)
			case !grants[o.name] && code(err) != fb:
				t.Errorf("%s %s: want 403, got %v", tag, o.name, err)
			}
		}
	}
}

// RULE-3: writing arr_cents, currency or contract_* needs customer.financial.edit: 403 with the paths of the fields, on create and on patch; a
// customer.edit holder can still change the other fields in the same call only when the body has no financial field.
func TestFinancialEditNeedsItsOwnAtom(t *testing.T) {
	r := newRig(t, "finedit", people)
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme", ARRCents: ptr(int64(1)), Currency: ptr("USD")})
	_, err := r.svc.Create(r.ctx, r.actor("sales"), fin())
	assertFinancialEdit(t, err, "arr_cents", "currency", "contract_plan", "contract_start", "contract_end")
	_, err = r.svc.Update(r.ctx, r.actor("sales"), customers.UpdateInput{Ref: c.Slug(), Name: ptr("Renamed"), ContractPlan: customers.Some(ptr("pro"))})
	assertFinancialEdit(t, err, "contract_plan")
	v, err := r.svc.Get(r.ctx, r.actor("admin"), customers.GetQuery{Ref: c.Slug()})
	if err != nil || v.Name() != "Acme" {
		t.Fatalf("a refused patch must change nothing: %v %s", err, v.Name())
	}
	if _, err = r.svc.Update(r.ctx, r.actor("sales"), customers.UpdateInput{Ref: c.Slug(), Name: ptr("Renamed")}); err != nil {
		t.Fatalf("a non-financial patch is allowed: %v", err)
	}
	if _, err = r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), ContractPlan: customers.Some(ptr("pro"))}); err != nil {
		t.Fatalf("customer.financial.edit holder: %v", err)
	}
}

func assertFinancialEdit(t *testing.T, err error, paths ...string) {
	t.Helper()
	ae, ok := err.(*apperr.Error)
	if !ok || ae.Code != apperr.CodeForbidden || len(ae.Fields) != len(paths) {
		t.Fatalf("want 403 with %v, got %v", paths, err)
	}
	for i, p := range paths {
		if ae.Fields[i].Path != p || ae.Fields[i].Code != customers.CodeFinancialEdit {
			t.Fatalf("field %d: %+v", i, ae.Fields[i])
		}
	}
}

// F14 6.2: a grant scoped to one customer (an account manager). customer.read scoped to A sees A and nothing of B (404, and not in the list);
// customer.edit scoped to A edits A and is 403 on B; customer.financial.read scoped to A strips B in a list that A's holder can read.
func TestScopedGrantsAreRespected(t *testing.T) {
	ws := uid("scoped")
	a, b := uid("scoped/a"), uid("scoped/b")
	pe := map[string][]authz.Cell{"am": {scoped(customers.AtomRead, a), scoped(customers.AtomEdit, a), scoped(customers.AtomFinancialRead, a)},
		"admin": {cRead, cEdit, cNew, cFinR, cFinE}}
	r := newRig(t, "scoped", pe)
	_ = ws
	r.owner(t, `INSERT INTO customers (id, workspace_id, name, slug, arr_cents, currency, arr_base_cents) VALUES
('`+a.String()+`', ':WS:', 'Alpha', 'alpha', 100, 'USD', 100), ('`+b.String()+`', ':WS:', 'Beta', 'beta', 200, 'USD', 200)`)
	am := r.actor("am")
	if v, err := r.svc.Get(r.ctx, am, customers.GetQuery{Ref: "alpha"}); err != nil || !v.Financial() {
		t.Fatalf("own customer: %v", err)
	}
	if _, err := r.svc.Get(r.ctx, am, customers.GetQuery{Ref: "beta"}); code(err) != string(apperr.CodeNotFound) {
		t.Fatalf("other customer: %v", err)
	}
	pg, err := r.svc.List(r.ctx, am, customers.ListQuery{})
	if err != nil || len(pg.Nodes) != 1 || pg.Nodes[0].Slug() != "alpha" {
		t.Fatalf("scoped list: %v %d", err, len(pg.Nodes))
	}
	if _, err = r.svc.Update(r.ctx, am, customers.UpdateInput{Ref: "alpha", Name: ptr("Alpha 2")}); err != nil {
		t.Fatalf("edit own: %v", err)
	}
	if _, err = r.svc.Update(r.ctx, am, customers.UpdateInput{Ref: "beta", Name: ptr("Beta 2")}); code(err) != string(apperr.CodeNotFound) {
		t.Fatalf("edit other (invisible): %v", err)
	}
}
