package visibility

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// l1ok is the rendered L1 clause read for one row.
func l1ok(tc teamClause, x row) bool {
	switch tc.kind {
	case teamOmit:
		return true
	case teamFalse:
		return false
	}
	return in(tc.ids, x.team)
}

// compiled runs what Compose runs on a plan: pred under the pin, the team clause, and the assumption the clause allows.
func compiled(plan authz.Plan, spec Spec, ac *ActorContext, pin uuid.UUID) (pred, teamClause, error) {
	p, err := buildPred(plan.Terms(), spec, pin)
	if err != nil {
		return p, teamClause{}, err
	}
	tc := planTeams(ac, p, pin, false)
	if tc.kind == teamSet {
		p = p.assume(tc.ids)
	}
	return p, tc, nil
}

// checkPopulation compares the composed predicate (L1 clause and pred, after every simplification) with authz.Can and team visibility.
// A row shown although Can or the teams deny it is a leak and always fatal.
func checkPopulation(t *testing.T, seed int64, pinned, noCustomer bool) (agree, allowed, overDeny int) {
	t.Helper()
	pop := genPopulation(seed, 120, 60, noCustomer)
	clk := clock.Fake(t0)
	eng := authzOf(t, pop.w, clk)
	c := NewComposerWith(eng, Options{Snapshots: pop.w, Clock: clk}, NewL1Teams(pop.w, nil)).(*composer)
	spec, _ := DefaultRegistry().Get("issue")
	q := &fakeQ{teams: pop.teams}
	for _, u := range pop.users {
		cx := txCtx(q, u, epA)
		plan, err := eng.Plan(cx, actorOf(u), "issue.read")
		ac, err2 := c.load(context.Background(), q, wsID, u)
		if err != nil || err2 != nil {
			t.Fatal(err, err2)
		}
		for _, pin := range append([]uuid.UUID{uuid.Nil}, gTeams[:3]...) {
			if (pin != uuid.Nil) != pinned {
				continue
			}
			p, tc, err := compiled(plan, spec, ac, pin)
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range pop.rows {
				if pin != uuid.Nil && x.team != pin {
					continue
				}
				dec, err := eng.Can(cx, actorOf(u), "issue.read", x.scope())
				if err != nil {
					t.Fatal(err)
				}
				want, got := dec.Allow && in(ac.Visible, x.team), p.eval(x) && l1ok(tc, x)
				switch {
				case got && !want:
					t.Fatalf("LEAK seed %d user %v pin %v row %v kind=%v", seed, u, pin, x.id, tc.kind)
				case !got && want && noCustomer:
					overDeny++
					continue
				case got != want:
					t.Fatalf("seed %d user %v pin %v row %v: composed=%v want=%v kind=%v", seed, u, pin, x.id, got, want, tc.kind)
				}
				agree++
				if got {
					allowed++
				}
			}
		}
	}
	return agree, allowed, overDeny
}

func TestComposedAgreesWithCan(t *testing.T) {
	var n, ok int
	for seed := int64(1); seed <= 6; seed++ {
		a, b, _ := checkPopulation(t, seed, false, false)
		n, ok = n+a, ok+b
	}
	if n < 40000 || ok < 2000 || ok > n-2000 {
		t.Fatalf("population must exercise both outcomes: %d decisions, %d allowed", n, ok)
	}
	t.Logf("%d decisions, %d allowed, 0 disagreements", n, ok)
}

func TestPinnedComposedAgreesWithCan(t *testing.T) {
	if a, _, _ := checkPopulation(t, 7, true, false); a < 2000 {
		t.Fatal(a)
	}
}

// Members without a customer (F00-U93): the same_customer deny of Terms matches only the rows without a customer (TermUnset), as Can does,
// so the composed predicate neither shows a row Can denies nor hides a row Can allows.
func TestNoLeakWhenTheActorHasNoCustomer(t *testing.T) {
	var over, n int
	for seed := int64(11); seed <= 14; seed++ {
		a, _, o := checkPopulation(t, seed, false, true)
		n, over = n+a, over+o
	}
	if over != 0 || n < 5000 {
		t.Fatalf("%d rows hidden by the stricter Terms and allowed by Can (%d agreeing decisions)", over, n)
	}
}
