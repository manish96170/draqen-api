//go:build dbtest

package security

import (
	"context"
	"fmt"
)

// collabTickets: the replay guard is still a global table with no tenant column, no RLS and no policy, and the app role holds INSERT and SELECT
// (the column grant of B61-COLLAB1) but no UPDATE, DELETE or TRUNCATE.
func collabTickets(name string) func(context.Context, env, []table) error {
	return func(_ context.Context, _ env, tabs []table) error {
		t, err := find(tabs, name)
		switch {
		case err != nil:
			return err
		case t.Tenant:
			return fmt.Errorf("%s gained a workspace_id column: isolate it instead of exempting it", name)
		case t.RLS || len(t.Policies) > 0:
			return fmt.Errorf("%s gained row level security or a tenant policy: remove the exemption and let the suite test it", name)
		case t.Upd || t.Del || t.Trunc:
			return fmt.Errorf("%s: the app role gained UPDATE, DELETE or TRUNCATE", name)
		}
		return nil
	}
}
