package authz

import (
	"strings"

	"github.com/google/uuid"
)

// grant is one assignment the actor holds at use time. allowOK is false when the access level clamp removes its allow cells; its deny
// cells still count, so a clamp can never lift a deny.
type grant struct {
	a       Assignment
	role    *roleIdx
	allowOK bool
}

func isCommentAtom(atom string) bool {
	return strings.HasPrefix(atom, "comment.") || strings.HasPrefix(atom, "issue.comment.")
}

// clampAllows applies the access_level clamp of 01 4.2 step 6; an unknown level allows nothing.
func (r *run) clampAllows(level string) bool {
	switch level {
	case "", "full":
		return true
	case "read":
		return r.info.APIScope == "read"
	case "comment":
		return r.info.APIScope == "read" || isCommentAtom(r.atom)
	}
	return false
}

// collect is step 6: the implicit base assignment, the direct and group assignments and active elevations, minus expired ones and
// those whose role member type differs from the membership's.
func (r *run) collect() []grant {
	now := r.e.d.Clock.Now()
	var out []grant
	add := func(a Assignment) {
		role, ok := r.ws.roles[a.RoleID]
		if !ok || role.memberType != r.as.MemberType {
			return
		}
		if a.ExpiresAt != nil && !now.Before(*a.ExpiresAt) {
			return
		}
		out = append(out, grant{a: a, role: role, allowOK: r.clampAllows(a.AccessLevel)})
	}
	if r.as.BaseRoleID != uuid.Nil {
		add(Assignment{RoleID: r.as.BaseRoleID, ScopeType: "workspace", Source: "base"})
	}
	for _, a := range r.as.Assignments {
		add(a)
	}
	return out
}
