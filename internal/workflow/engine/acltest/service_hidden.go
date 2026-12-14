package acltest

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func hrow(status int, kind, ref string) HiddenRow {
	return HiddenRow{Status: status, Subject: Subject{Kind: kind, Ref: ref}}
}

// HiddenCases is the contract of HiddenStatusIDs (RULE-14): a status is hidden when any row matches the actor's holdings, inherited roles included.
func HiddenCases() []HiddenCase {
	return []HiddenCase{
		{Name: "no rows", User: UserDev, Want: nil},
		{Name: "own role hides", Rows: []HiddenRow{hrow(1, "role", RoleDev)}, User: UserDev, Want: []int{1}},
		{Name: "other role does not hide", Rows: []HiddenRow{hrow(1, "role", RoleQA)}, User: UserDev, Want: nil},
		{Name: "group hides", Rows: []HiddenRow{hrow(2, "group", GroupOps)}, User: UserQA, Want: []int{2}},
		{Name: "member type hides", Rows: []HiddenRow{hrow(2, "member_type", "customer")}, User: UserCustomer, Want: []int{2}},
		{Name: "inherited role hides", Rows: []HiddenRow{hrow(1, "role", RoleQA)}, User: UserDev, Inherited: []string{RoleQA}, Want: []int{1}},
		{Name: "inherited role ignored without team.inherit.access", Rows: []HiddenRow{hrow(1, "role", RoleQA)}, User: UserDev, Inherited: []string{RoleQA}, NoInherit: true, Want: nil},
	}
}

// RunHidden executes HiddenCases; the factory builds the world with the rows as status_visibility of the case team.
func RunHidden(t *testing.T, f func(t *testing.T, c HiddenCase) Instance) {
	t.Helper()
	for _, c := range HiddenCases() {
		t.Run(c.Name, func(t *testing.T) {
			in := f(t, c)
			var got map[uuid.UUID]struct{}
			call := func(ctx context.Context, q db.Querier) (err error) {
				got, err = in.Hidden(ctx, q)
				return err
			}
			var err error
			if in.Within != nil {
				err = in.Within(call)
			} else {
				err = call(context.Background(), in.Q)
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(c.Want) {
				t.Fatalf("hidden %v, want statuses %v", got, c.Want)
			}
			for _, i := range c.Want {
				if _, ok := got[in.Statuses[i]]; !ok {
					t.Fatalf("status %d not hidden: %v", i, got)
				}
			}
		})
	}
}
