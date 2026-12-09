package authz

import (
	"slices"

	"github.com/google/uuid"
)

// sameCustomerAlts is the same_customer condition ANDed onto one group. Can reads it as: row customer unknown is unknown, a row of
// another customer is no, and an actor without a customer never matches a known customer. So an actor with a customer matches that
// customer's rows (and unknown rows on the deny side); an actor without one never matches an allow, and a deny matches only the rows
// whose customer is unknown (TermUnset), never every row of the scope.
func sameCustomerAlts(a group, cu uuid.UUID, deny bool) []group {
	switch {
	case cu != uuid.Nil:
		return []group{append(slices.Clone(a), Term{Kind: TermIs, Col: ColCustomer, IDs: []uuid.UUID{cu}})}
	case deny:
		return []group{append(slices.Clone(a), Term{Kind: TermUnset, Col: ColCustomer})}
	}
	return nil
}
