//go:build dbtest

package customers_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// A cursor is validated BEFORE any row is read and is bound to the workspace, the actor, the order, the direction, the archived switch and the filters:
// malformed, tampered, another actor's, another sort's, another direction's and another filter's cursors are all 422 cursor_invalid.
func TestCursorIsBoundToActorSortAndFilter(t *testing.T) {
	pe := map[string][]authz.Cell{"admin": people["admin"], "admin2": people["admin"], "sales": people["sales"]}
	r := newRig(t, "cursor", pe)
	r.seedList(t, 20)
	base := customers.ListQuery{First: 3, OrderBy: "last_activity_at", OrderDir: "desc"}
	p, err := r.svc.List(r.ctx, r.actor("admin"), base)
	if err != nil || p.PageInfo.EndCursor == nil {
		t.Fatalf("%v", err)
	}
	good := *p.PageInfo.EndCursor
	next := base
	next.After = good
	if _, err = r.svc.List(r.ctx, r.actor("admin"), next); err != nil {
		t.Fatalf("the cursor of the same query must open: %v", err)
	}
	flip := good[:len(good)-2] + map[bool]string{true: "AA", false: "BB"}[!strings.HasSuffix(good, "AA")]
	other := func(f func(q *customers.ListQuery)) customers.ListQuery {
		q := next
		f(&q)
		return q
	}
	cases := map[string]struct {
		tag string
		q   customers.ListQuery
	}{
		"empty garbage":  {"admin", other(func(q *customers.ListQuery) { q.After = "!!!" })},
		"truncated":      {"admin", other(func(q *customers.ListQuery) { q.After = good[:10] })},
		"tampered":       {"admin", other(func(q *customers.ListQuery) { q.After = flip })},
		"foreign actor":  {"admin2", next},
		"wrong sort":     {"admin", other(func(q *customers.ListQuery) { q.OrderBy = "name" })},
		"wrong dir":      {"admin", other(func(q *customers.ListQuery) { q.OrderDir = "asc" })},
		"wrong filter":   {"admin", other(func(q *customers.ListQuery) { q.Filter.Statuses = []string{"active"} })},
		"wrong q":        {"admin", other(func(q *customers.ListQuery) { q.Filter.Q = "cust" })},
		"wrong archived": {"admin", other(func(q *customers.ListQuery) { q.IncludeArchived = true })},
	}
	for name, tc := range cases {
		if _, err := r.svc.List(r.ctx, r.actor(tc.tag), tc.q); code(err) != customers.CodeCursorInvalid {
			t.Errorf("%s: %v", name, err)
		}
	}
	other2 := newRig(t, "cursor2", pe)
	if _, err := other2.svc.List(other2.ctx, other2.actor("admin"), next); code(err) != customers.CodeCursorInvalid {
		t.Errorf("another workspace's cursor: %v", err)
	}
}

// A service built without a cursor ring fails closed: a page with rows cannot be sealed, and a cursor cannot be opened.
func TestListWithoutARingFailsClosed(t *testing.T) {
	r := newRig(t, "noring", people)
	r.seedList(t, 3)
	az, ld := realAuth(r.ws, people)
	vis := visibility.NewComposerWith(az, visibility.Options{Clock: clock.System(), Snapshots: ld}, visibility.NewL1Teams(ld, nil), visibility.NewL1cOrg(nil),
		visibility.NewL2MemberType(nil, nil, nil), visibility.NewL3Permission(nil))
	svc, err := customers.New(r.h, az, vis, &testkit.Entitlements{Keys: map[string]bool{"customers": true}}, customers.PgStore{}, func() uuid.UUID { return uuid.New() }, customers.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.List(r.ctx, r.actor("admin"), customers.ListQuery{}); !errors.Is(err, customers.ErrNoCursorKey) {
		t.Fatalf("a page with rows without a ring: %v", err)
	}
	if _, err = svc.List(r.ctx, r.actor("admin"), customers.ListQuery{After: "abc"}); !errors.Is(err, customers.ErrNoCursorKey) {
		t.Fatalf("a cursor without a ring: %v", err)
	}
}

// The defaults are part of the binding: a cursor from a request that left order_by and order_dir out opens under the explicit defaults, and the other
// way round; the page size does not matter.
func TestCursorBindsTheNormalizedQuery(t *testing.T) {
	r := newRig(t, "cursordef", people)
	r.seedList(t, 12)
	p, err := r.svc.List(r.ctx, r.actor("admin"), customers.ListQuery{First: 3})
	if err != nil || p.PageInfo.EndCursor == nil {
		t.Fatal(err)
	}
	for _, q := range []customers.ListQuery{{First: 5, After: *p.PageInfo.EndCursor, OrderBy: "name", OrderDir: "asc"}, {After: *p.PageInfo.EndCursor}} {
		if _, err = r.svc.List(r.ctx, r.actor("admin"), q); err != nil {
			t.Fatalf("%+v: %v", q, err)
		}
	}
}
