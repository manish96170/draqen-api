//go:build dbtest

package security

import "fmt"

// denyChecks: a policy-less relation must deny every row operation to both tenants, and TRUNCATE (which RLS never filters) to everyone.
// It runs for every default-denied partition, also those without SELECT, and after the parent routed rows of both tenants into the child.
func denyChecks(e env, t table, ops map[string]bool) (f []string) {
	bad := func(format string, a ...any) { f = append(f, t.full()+": "+fmt.Sprintf(format, a...)) }
	for _, ws := range []string{wsA, wsB} {
		if t.Sel {
			ops["read"] = true
			if n, err := count(e, ws, "SELECT count(*) FROM "+t.q()); (err != nil && state(err) != "42501") || n != 0 {
				bad("default-denied partition returned %d rows (%s)", n, state(err))
			}
		}
		if t.Upd {
			ops["update"] = true
			if n, err := affected(e, ws, "UPDATE "+t.q()+" SET workspace_id = workspace_id"); (err != nil && state(err) != "42501") || n != 0 {
				bad("default-denied partition updated %d rows (%s)", n, state(err))
			}
		}
		if t.Del {
			ops["delete"] = true
			if n, err := affected(e, ws, "DELETE FROM "+t.q()); (err != nil && state(err) != "42501") || n != 0 {
				bad("default-denied partition deleted %d rows (%s)", n, state(err))
			}
		}
	}
	ops["truncate"] = true
	if _, err := affected(e, wsB, "TRUNCATE "+t.q()); t.Trunc || state(err) != "42501" {
		bad("app role can TRUNCATE (privilege %v, %s)", t.Trunc, state(err))
	}
	return f
}
