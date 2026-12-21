package filter

import "testing"

// Accounting of TestQLWithCombinationsRoundTrip: 3 keys x 1470 member objects x 4 compositions. The one rejection class is a quantifier
// member on `state`: it is a to-one relation without some/every/none (Validate: filter.bad_operator). Every other document must
// validate, print and round-trip. The numbers are asserted so that a change of the matrix or of Validate cannot go unnoticed.
const (
	withMatrixTotal      = 5628
	withMatrixRoundTrips = 4139
	withMatrixRejected   = 1489
)

func checkAccounting(t *testing.T, total, n int, rejected map[string]int) {
	t.Helper()
	if f, _ := Lookup(EntityIssue, "state"); has(f.Ops, "some") || has(f.Ops, "every") || has(f.Ops, "none") {
		t.Fatal("state now has quantifiers: the rejection class below no longer holds")
	}
	if len(rejected) != 1 || rejected["state filter.bad_operator"] != withMatrixRejected {
		t.Errorf("unexpected rejection classes: %v (want only state filter.bad_operator = %d)", rejected, withMatrixRejected)
	}
	if total != withMatrixTotal || n != withMatrixRoundTrips || total != n+withMatrixRejected {
		t.Errorf("accounting drifted: total %d (want %d), round-tripped %d (want %d)", total, withMatrixTotal, n, withMatrixRoundTrips)
	}
}
