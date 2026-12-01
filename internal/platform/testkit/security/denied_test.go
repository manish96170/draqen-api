//go:build dbtest

package security

import "fmt"

// noPrivilege: an operation the app role holds no privilege for must be refused with 42501 for either tenant, whatever the policies say
// (a table reached only through definer functions, a read-only table). The catalogue and the behaviour must agree.
func noPrivilege(e env, t table, bad func(string, ...any), did func(string)) {
	for _, op := range []struct {
		name, q string
		has     bool
	}{
		{"read", "SELECT count(*) FROM " + t.q(), t.Sel},
		{"update", "UPDATE " + t.q() + " SET workspace_id = workspace_id", t.Upd},
		{"delete", "DELETE FROM " + t.q(), t.Del},
	} {
		if op.has {
			continue
		}
		did("no-" + op.name)
		for _, ws := range []string{wsA, wsB} {
			if _, err := affected(e, ws, op.q); state(err) != "42501" {
				bad("%s without the privilege was not refused with 42501 (%s)", op.name, state(err))
			}
		}
	}
}

// placedAs proves as the owner (the app role may have no SELECT on a partition, and a partition has no policy) that the row of ws
// routed through the parent really sits in the child: the parent exposes tableoid, and the parent's policy holds for the owner too.
func placedAs(e env, parent, kid table, ws string) error {
	return ownerAs(e, ws, fmt.Sprintf(`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM %s WHERE tableoid = '%s'::regclass AND workspace_id = '%s') THEN RAISE EXCEPTION 'not placed'; END IF; END $$`,
		parent.q(), kid.q(), ws))
}
