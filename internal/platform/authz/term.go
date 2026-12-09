package authz

import "github.com/google/uuid"

// TermKind is the closed set of term kinds.
type TermKind string

const (
	TermIn   TermKind = "in"   // Col = ANY(IDs) (or Strs for status_category)
	TermIs   TermKind = "is"   // Col equals the single value in IDs[0]; assignee: the actor is among the assignees
	TermAll  TermKind = "all"  // true
	TermNone TermKind = "none" // false
	// TermUnset: Col is unknown (NULL) for the row. Only a deny group carries it: a deny condition counts as matched on an unknown attribute
	// (the reading of Can), so a same_customer deny of an actor without a customer matches exactly the rows without a customer.
	TermUnset TermKind = "unset"
)

// LogicalCol is the closed set of logical columns of data-model 01 4.3/4.4; the last three are additive (scopes issue_type and label
// and the condition status_category_in of the 4.4 tables cannot be expressed otherwise).
type LogicalCol string

const (
	ColTeam          LogicalCol = "team_id"
	ColProject       LogicalCol = "project_id"
	ColCustomer      LogicalCol = "customer_id"
	ColCreatedBy     LogicalCol = "created_by_id"
	ColAssignee      LogicalCol = "assignee"
	ColVisibility    LogicalCol = "visibility"
	ColSecurityLevel LogicalCol = "security_level_id"
	ColIssueType     LogicalCol = "issue_type_id"
	ColLabel         LogicalCol = "label_id"
	ColStatusCat     LogicalCol = "status_category"
)

// Term is one read-only predicate of the L3 plan. Terms with the same Group are ANDed (one grant cell: scope AND condition). The L3 of
// 01 4.4 is: NOT (OR of the negated groups) AND (OR of the other groups). Strs carries status categories (additive).
type Term struct {
	Kind    TermKind
	Col     LogicalCol
	IDs     []uuid.UUID
	Negated bool
	Group   int
	Strs    []string
}
