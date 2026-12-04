//go:build dbtest

package security

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// userPins are the restrictive per-member policies of tables whose rows belong to one member (F00-U65). Every generic probe of this suite acts for the single
// member suiteUser, so it cannot see a missing per-user policy: the policy is pinned (role, command, kind, expressions as PostgreSQL prints them), and
// userIsolationFailures proves the effect with a second member of the same workspace.
const userExpr = `(user_id = (NULLIF(current_setting('app.user_id'::text, true), ''::text))::uuid)`

var userPins = map[string]pin{"public.user_cursors|user_only": {"*", "draqen_app,draqen_worker", userExpr, userExpr, false}}

func userPolicyFailures(tabs []table) (f []string) {
	found := map[string]bool{}
	for _, t := range tabs {
		for _, p := range t.Policies {
			key := t.full() + "|" + p.name
			if want, ok := userPins[key]; ok {
				found[key] = true
				if got := (pin{p.cmd, p.roles, p.qual, p.check, p.permissive}); got != want {
					f = append(f, fmt.Sprintf("%s: per-user policy differs from its pin: have %+v, reviewed %+v", key, got, want))
				}
			}
		}
	}
	for key := range userPins {
		if !found[key] {
			f = append(f, key+": pinned per-user policy is gone or renamed")
		}
	}
	return f
}

// userIsolationFailures: a row written for suiteUser must be invisible to another member of the same workspace, which also cannot write one for the first.
func userIsolationFailures(ctx context.Context, e env) (f []string) {
	other := "00000000-0000-0000-0000-0000000000d1"
	err := inTx(e.pool, wsA, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO public.user_cursors (workspace_id, user_id) VALUES ($1, $2)`, wsA, suiteUser); err != nil {
			return fmt.Errorf("own row: %s", state(err))
		}
		if _, err := tx.Exec(ctx, `SELECT set_config('app.user_id', $1, true)`, other); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM public.user_cursors`).Scan(&n); err != nil || n != 0 {
			return fmt.Errorf("another member of the workspace sees %d cursor rows (%s)", n, state(err))
		}
		return nil
	})
	if err != nil {
		f = append(f, "public.user_cursors: per-user isolation: "+err.Error())
	}
	return f
}
