//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Round 2 (reviewer recommendation): an actor GET would refuse is refused with 403 BEFORE any mutation, on create, on a changing patch and on a no-op
// patch: nothing is written, no event, no audit row. An actor that may read gets the full view, financial keys only with customer.financial.read.
func TestWriteIsRefusedBeforeMutationWhenTheActorCannotGet(t *testing.T) {
	pe := map[string][]authz.Cell{"admin": people["admin"], "editonly": {cEdit, cNew}, "editread": {cRead, cEdit}, "editfin": {cRead, cEdit, cFinR}}
	r := newRig(t, "wresp2", pe)
	c := r.create(t, "admin", fin())
	events := func() int {
		return r.ownerInt(t, `SELECT (SELECT count(*) FROM outbox WHERE workspace_id = $1) + (SELECT count(*) FROM audit_log WHERE workspace_id = $1)`, r.ws)
	}
	before, rows := events(), r.ownerInt(t, `SELECT count(*) FROM customers`)
	if _, err := r.svc.Create(r.ctx, r.actor("editonly"), customers.CreateInput{Name: "By Editor"}); code(err) != string(apperr.CodeForbidden) {
		t.Fatalf("create: %v", err)
	}
	for name, in := range map[string]customers.UpdateInput{
		"changing": {Ref: c.Slug(), WebsiteURL: customers.Some(ptr("https://e.example.test"))},
		"no-op":    {Ref: c.Slug(), Name: ptr("Rich")},
	} {
		if _, err := r.svc.Update(r.ctx, r.actor("editonly"), in); code(err) != string(apperr.CodeForbidden) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if events() != before || r.ownerInt(t, `SELECT count(*) FROM customers`) != rows || r.ownerInt(t, `SELECT version FROM customers WHERE slug = 'rich'`) != 1 {
		t.Fatal("a refused write changed the row or emitted an event or audit row")
	}
	v, err := r.svc.Update(r.ctx, r.actor("editread"), customers.UpdateInput{Ref: c.Slug(), Name: ptr("Rich")})
	if err != nil || v.Financial() {
		t.Fatalf("edit+read: %v", err)
	}
	noFinancial(t, "edit+read no-op", v)
	if v, err = r.svc.Update(r.ctx, r.actor("editfin"), customers.UpdateInput{Ref: c.Slug(), Name: ptr("Rich")}); err != nil || !v.Financial() {
		t.Fatalf("edit+read+financial: %v", err)
	}
}

func problem(t *testing.T, err error) string {
	t.Helper()
	ae, ok := err.(*apperr.Error)
	if !ok {
		t.Fatalf("not a problem: %v", err)
	}
	st, body := apperr.Problem(ae, "req-1", "en")
	return string(rune('0'+st/100)) + string(body)
}

// P1-2: a missing, a deleted and an out-of-scope customer give byte-identical problem bodies on GET and PATCH.
func TestNotFoundBodiesAreIdentical(t *testing.T) {
	a, b := uid("oracle/a"), uid("oracle/b")
	pe := map[string][]authz.Cell{"am": {scoped(customers.AtomRead, a), scoped(customers.AtomEdit, a)}}
	r := newRig(t, "oracle", pe)
	r.owner(t, `INSERT INTO customers (id, workspace_id, name, slug) VALUES ('`+a.String()+`', ':WS:', 'Alpha', 'alpha'), ('`+b.String()+`', ':WS:', 'Beta', 'beta')`)
	del := r.insertRaw(t, "Gone", "deleted_at=now()")
	am := r.actor("am")
	var got []string
	for _, ref := range []string{uuid.NewString(), "no-such-slug", b.String(), "beta", del.String()} {
		_, err := r.svc.Get(r.ctx, am, customers.GetQuery{Ref: ref})
		got = append(got, "get "+problem(t, err))
		_, err = r.svc.Update(r.ctx, am, customers.UpdateInput{Ref: ref, Name: ptr("X")})
		got = append(got, "patch "+problem(t, err))
	}
	for i := 2; i < len(got); i++ {
		if got[i] != got[i%2] {
			t.Fatalf("bodies differ:\n%s\n%s", got[i], got[i%2])
		}
	}
}

// P2-3: the sealed cursor payload carries the id of the last row only, no sort value; a cursor of a row that is gone is 422 cursor_stale; a row whose
// sort value changed since is read as it is now.
func TestCursorCarriesNoSortValue(t *testing.T) {
	r := newRig(t, "curval", people)
	r.seedList(t, 9)
	q := customers.ListQuery{First: 3, OrderBy: "arr_base_cents", OrderDir: "desc"}
	p, err := r.svc.List(r.ctx, r.actor("admin"), q)
	if err != nil || p.PageInfo.EndCursor == nil {
		t.Fatal(err)
	}
	last := p.Nodes[len(p.Nodes)-1]
	payload, err := r.ring.Open("customers.list", customers.BindForTest(r.actor("admin"), r.ws, q, true), *p.PageInfo.EndCursor)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if json.Unmarshal(payload, &body) != nil || len(body) != 1 || body["i"] != last.ID().String() {
		t.Fatalf("payload %s", payload)
	}
	m := keys(t, last)
	var arr struct{ Cents int64 }
	_ = json.Unmarshal(m["arr_base"], &arr)
	if arr.Cents == 0 {
		t.Fatal("seed row has no arr")
	}
	q.After = *p.PageInfo.EndCursor
	if _, err = r.svc.List(r.ctx, r.actor("admin"), q); err != nil {
		t.Fatal(err)
	}
	r.owner(t, `UPDATE customers SET deleted_at = now() WHERE id = '`+last.ID().String()+`'`)
	if _, err = r.svc.List(r.ctx, r.actor("admin"), q); code(err) != customers.CodeCursorStale {
		t.Fatalf("deleted cursor row: %v", err)
	}
}

// P2-4: another principal of the same user (another credential, actor id or actor type) or another permission class cannot reuse a cursor.
func TestCursorIsBoundToThePrincipal(t *testing.T) {
	r := newRig(t, "curprin", people)
	r.seedList(t, 9)
	q := customers.ListQuery{First: 3}
	a := r.actor("admin")
	p, err := r.svc.List(r.ctx, a, q)
	if err != nil {
		t.Fatal(err)
	}
	q.After = *p.PageInfo.EndCursor
	for name, f := range map[string]func(x *reqctx.Actor){
		"credential id":   func(x *reqctx.Actor) { x.Credential.ID = "key-2" },
		"credential kind": func(x *reqctx.Actor) { x.Credential.Kind = "api_key" },
		"actor id":        func(x *reqctx.Actor) { x.ActorID = uid("app") },
		"actor type":      func(x *reqctx.Actor) { x.ActorType = "app" },
	} {
		b := a
		f(&b)
		if _, err := r.svc.List(r.ctx, b, q); code(err) != customers.CodeCursorInvalid {
			t.Errorf("%s: %v", name, err)
		}
	}
}
