package authz

import (
	"time"

	"github.com/google/uuid"
)

// Cond is one term of role_permissions.condition (01 3.17.1): Op is own_only, same_customer or status_category_in.
type Cond struct {
	Op     string
	Values []string
}

// Cell is one role_permissions row: Effect is "allow" or "deny"; ScopeType is workspace, team, project, issue_type, customer or label.
type Cell struct {
	ID         uuid.UUID
	Atom       string
	Effect     string
	Conds      []Cond
	ScopeType  string
	ScopeID    uuid.UUID
	OrphanedAt *time.Time
}

// Role is a role with its own cells; the base_role_id chain is flattened by the engine.
type Role struct {
	ID         uuid.UUID
	MemberType string
	BaseID     uuid.UUID
	Protected  bool
	Cells      []Cell
}

// Assignment is an active role assignment of the actor or of a group the actor is in (GroupID set); revoked rows are not loaded.
type Assignment struct {
	ID, RoleID, ScopeID, GroupID uuid.UUID
	ScopeType                    string // workspace, team, project, issue_type, customer, label
	AccessLevel                  string // "", "full", "read", "comment"
	Source                       string // direct, invitation, elevation, access_request, group, scim, blueprint
	ExpiresAt                    *time.Time
}

// TeamNode is one team of team_closure: Ancestors excludes the team itself; InheritAccess is the team setting team.inherit.access.
type TeamNode struct {
	Ancestors     []uuid.UUID
	InheritAccess bool
}

// Subject is one workflow_transition_acl subject: Kind role|group|member_type, ID for role and group, Value for member_type.
type Subject struct {
	Kind   string
	ID     uuid.UUID
	Value  string
	Effect string // allow, deny
}

// TransitionEdge is the ACL of one edge; uuid.Nil on a side means "any status" (03 3.4).
type TransitionEdge struct {
	From, To   uuid.UUID
	Restricted bool // access_mode = restricted
	Subjects   []Subject
}
