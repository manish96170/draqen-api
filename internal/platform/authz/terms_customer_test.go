package authz

import (
	"testing"

	"github.com/google/uuid"
)

func TestSameCustomerAlts(t *testing.T) {
	cu, base := uuid.New(), Term{Kind: TermIn, Col: ColTeam, IDs: []uuid.UUID{uuid.New()}}
	for name, c := range map[string]struct {
		cu   uuid.UUID
		deny bool
		want []Term
	}{
		"actor with a customer, allow": {cu: cu, want: []Term{base, {Kind: TermIs, Col: ColCustomer, IDs: []uuid.UUID{cu}}}},
		"actor with a customer, deny":  {cu: cu, deny: true, want: []Term{base, {Kind: TermIs, Col: ColCustomer, IDs: []uuid.UUID{cu}}}},
		"no customer, deny":            {deny: true, want: []Term{base, {Kind: TermUnset, Col: ColCustomer}}},
		"no customer, allow":           {},
	} {
		got := sameCustomerAlts(group{base}, c.cu, c.deny)
		if c.want == nil {
			if len(got) != 0 {
				t.Errorf("%s: %v", name, got)
			}
			continue
		}
		if len(got) != 1 || len(got[0]) != 2 || got[0][0].Kind != base.Kind || got[0][1].Kind != c.want[1].Kind ||
			got[0][1].Col != ColCustomer || len(got[0][1].IDs) != len(c.want[1].IDs) {
			t.Errorf("%s: %v", name, got)
		}
	}
}
