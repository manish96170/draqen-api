//go:build dbtest

package customers_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
)

func TestUpdateIsGatedAndVersioned(t *testing.T) {
	q := newReqRig(t, "lf6", nil)
	r := q.req(t, "admin", q.c1, "a")
	title := "t"
	up, err := q.svc.UpdateRequest(q.ctx, q.actor("admin"), customers.RequestUpdate{ID: r, Title: customers.Some(&title), ExpectedVersion: ptr(1)})
	if err != nil || up.Version != 2 {
		t.Fatalf("%v %+v", err, up)
	}
	_, err = q.svc.UpdateRequest(q.ctx, q.actor("admin"), customers.RequestUpdate{ID: r, Title: customers.Some(&title), ExpectedVersion: ptr(1)})
	if httpStatus(err) != "409" {
		t.Fatalf("got %v", err)
	}
	if cur := currentOf(t, err); cur == "" {
		t.Fatalf("a reader's 409 carries the current object")
	}
}

func TestOwnOnlyEditAndCustomerIDNotPatchable(t *testing.T) {
	q := newReqRig(t, "lf7", nil)
	mine := q.req(t, "own", q.c1, "mine")
	theirs := q.req(t, "admin", q.c1, "theirs")
	title := "x"
	if _, err := q.svc.UpdateRequest(q.ctx, q.actor("own"), customers.RequestUpdate{ID: mine, Title: customers.Some(&title)}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.svc.UpdateRequest(q.ctx, q.actor("own"), customers.RequestUpdate{ID: theirs, Title: customers.Some(&title)}); httpStatus(err) != "403" {
		t.Fatalf("own_only: %v", err)
	}
	if _, ok := any(customers.RequestUpdate{}).(interface{ SetCustomer() }); ok {
		t.Fatal("customer_id must not be patchable")
	}
	if got := q.ownerStr(t, `SELECT customer_id::text FROM customer_requests WHERE id = $1`, mine); got != q.c1.String() {
		t.Fatal(got)
	}
}

func TestRequestFieldValidation(t *testing.T) {
	q := newReqRig(t, "lf8", nil)
	for name, in := range map[string]customers.RequestCreate{
		"source":   {CustomerRef: q.c1.String(), Body: q.body("a"), Source: "fax"},
		"priority": {CustomerRef: q.c1.String(), Body: q.body("a"), NeedsPriority: ptr(9)},
		"nobody":   {CustomerRef: q.c1.String()},
		"bare":     {CustomerRef: q.c1.String(), Body: &customers.RichText{JSON: []byte(`{"type":"doc"}`)}},
	} {
		if _, err := q.svc.CreateRequest(q.ctx, q.actor("admin"), in); httpStatus(err) != "422" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := q.svc.CreateRequest(q.ctx, q.actor("reader"), customers.RequestCreate{CustomerRef: q.c1.String(), Body: q.body("a")}); httpStatus(err) != "403" {
		t.Errorf("reader create: %v", err)
	}
	_ = uuid.Nil
}
