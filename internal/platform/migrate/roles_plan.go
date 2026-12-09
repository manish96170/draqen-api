package migrate

import (
	"fmt"
	"sort"
)

// RolesPlan is the dry run of Roles: the steps it would take, in order. It opens no connection and resolves no secret, so it holds and prints none;
// a reference is shown as given (a reference is a name, not a value).
func RolesPlan(p RolesParams) ([]string, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	plan := []string{
		"connect directly as the bootstrap principal (CREATEROLE) and refuse a draqen runtime role",
		"take the advisory lock draqen-roles-bootstrap",
		"run " + p.script() + " (creates the missing roles NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION, verifies existing ones, never alters them)",
	}
	roles := make([]string, 0, len(p.Refs))
	for r := range p.Refs {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	for _, r := range roles {
		plan = append(plan, fmt.Sprintf("set the credentials of %s from %s (SCRAM-SHA-256 verifier computed locally)", r, p.Refs[r]))
	}
	return append(plan, "verify the roles (db.AssertRoles) on the same connection", "release the lock; migrations follow on their own connection"), nil
}
