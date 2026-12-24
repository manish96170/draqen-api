package releases

import (
	"time"

	"github.com/google/uuid"
)

// State is the stored state of a version (RULE-24, contract schema PlanningVersionState).
type State string

const (
	StatePlanned    State = "planned"
	StateInProgress State = "in_progress"
	StateReleased   State = "released"
	StateArchived   State = "archived"
)

// Valid reports whether s is one of the four states.
func (s State) Valid() bool {
	switch s {
	case StatePlanned, StateInProgress, StateReleased, StateArchived:
		return true
	}
	return false
}

// ScopeType is the scope of a version: the whole workspace, one team or one project (RULE-22, RULE-23).
type ScopeType string

const (
	ScopeWorkspace ScopeType = "workspace"
	ScopeTeam      ScopeType = "team"
	ScopeProject   ScopeType = "project"
)

// Kind is the link kind of issue_versions; affects and fix are independent (RULE-23).
type Kind string

const (
	KindFix     Kind = "fix"
	KindAffects Kind = "affects"
)

// MaxPageSize is the hard ceiling of a page, also the schema maximum of releases.list_page_cap; the setting (default 100) is what a caller meets.
const (
	MaxPageSize     = 250
	DefaultPageSize = 50
)

// Counters are the stored rollups of a version (maintained by the counters consumer, F11-12).
type Counters struct{ Issues, Fixed, Done, Unresolved, Restricted int }

// Version is one row of versions. ReleaseID is the id of its releases row, when there is one.
type Version struct {
	ID, WorkspaceID              uuid.UUID
	ScopeType                    ScopeType
	TeamID, ProjectID, ReleaseID *uuid.UUID
	Name                         string
	Description                  *string
	State                        State
	StartDate, ReleaseDate       *time.Time
	ReleasedAt                   *time.Time
	SortKey                      string
	Counters                     Counters
	Origin                       string
	Version                      int
	CreatedAt, UpdatedAt         time.Time
	ArchivedAt, DeletedAt        *time.Time
}

// Opt is an optional column value of a patch: Set false leaves the column alone, Set with a nil Val clears it.
type Opt[T any] struct {
	Set bool
	Val *T
}

// Page is one keyset page. EndCursor is empty when the page has no rows.
type Page[T any] struct {
	Nodes     []T
	EndCursor string
	HasNext   bool
}

// NewVersion is the insert input of the store. SortKey is already chosen by the caller.
type NewVersion struct {
	ID, WorkspaceID        uuid.UUID
	ScopeType              ScopeType
	TeamID, ProjectID      *uuid.UUID
	Name                   string
	Description            *string
	StartDate, ReleaseDate *time.Time
	SortKey                string
	CreatedByID            *uuid.UUID
}

// Change is the computed column set of an update; a nil pointer or an unset Opt leaves the column alone.
type Change struct {
	Name                   *string
	Description            Opt[string]
	StartDate, ReleaseDate Opt[time.Time]
	State                  *State
	ReleasedAt, ArchivedAt Opt[time.Time]
	SortKey                *string
}

// ListQuery filters and pages versions; the order is (sort_key, id). TeamID and ProjectID match the version's own scope columns.
type ListQuery struct {
	TeamID, ProjectID *uuid.UUID
	States            []State
	Q                 string
	IncludeArchived   bool
	// Viewer, when set, hides the versions of private teams the user is not a member of; nil means no team filter (system callers).
	Viewer *uuid.UUID
	First  int
	After  string
}

// IssueRow is one issue of a version scope page (contract PlanningVersionIssuesPage).
type IssueRow struct {
	ID, StatusID, IssueTypeID uuid.UUID
	Identifier, Title         string
	StatusCategory, SortKey   string
	AssigneeIDs               []uuid.UUID
	Priority                  int
}

// IssuesQuery pages the issues linked to a version with the given kind. Unresolved nil means all, true the open ones, false the finished ones.
type IssuesQuery struct {
	VersionID  uuid.UUID
	Kind       Kind
	Unresolved *bool
	First      int
	After      string
}
