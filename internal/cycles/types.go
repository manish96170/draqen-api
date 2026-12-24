package cycles

import (
	"time"

	"github.com/google/uuid"
)

// State is the computed state of a cycle (RULE-6, contract schema CycleState). It is never stored.
type State string

const (
	StateUpcoming  State = "upcoming"
	StateCurrent   State = "current"
	StateCooldown  State = "cooldown"
	StateCompleted State = "completed"
)

// Valid reports whether s is one of the four states.
func (s State) Valid() bool {
	switch s {
	case StateUpcoming, StateCurrent, StateCooldown, StateCompleted:
		return true
	}
	return false
}

// CapacityUnit is the unit capacity and estimates of a cycle are counted in.
type CapacityUnit string

const (
	UnitPoints CapacityUnit = "points"
	UnitHours  CapacityUnit = "hours"
	UnitIssues CapacityUnit = "issues"
)

// Counters are the stored rollups of a cycle (maintained by the rollups consumer, F11-07).
type Counters struct {
	Scope, Started, Completed, Canceled int
	ScopeEstimate, CompletedEstimate    float64
	ScopeAdded, ScopeRemoved            int
	CapacityTotal                       float64
	Restricted                          int
}

// Cycle is one row of cycles plus its computed State.
type Cycle struct {
	ID, WorkspaceID, TeamID uuid.UUID
	Number                  int
	Name, Description       *string
	StartsAt, EndsAt        time.Time
	CooldownEndsAt          time.Time
	CompletedAt             *time.Time
	CompletionUndoneAt      *time.Time
	AutoCreated             bool
	ReviewDocumentID        *uuid.UUID
	CapacityUnit            CapacityUnit
	Counters                Counters
	Version                 int
	CreatedAt, UpdatedAt    time.Time
	ArchivedAt, DeletedAt   *time.Time
	State                   State
}

// Order is the list order; the keyset is (starts_at, id) in the same direction.
type Order string

const (
	OrderStartsDesc Order = "starts_at_desc"
	OrderStartsAsc  Order = "starts_at_asc"
)

// MaxPageSize is the hard ceiling of a page, also the schema maximum of cycles.list_page_cap. The page cap setting (default 100) is what a caller meets.
const (
	MaxPageSize     = 250
	DefaultPageSize = 50
)

// ListQuery filters and pages the cycles of one team. States empty means all states.
type ListQuery struct {
	TeamID         uuid.UUID
	States         []State
	IncludeDeleted bool
	Order          Order
	First          int
	After          string
}

// Page is one keyset page. EndCursor is empty when the page has no rows.
type Page[T any] struct {
	Nodes     []T
	EndCursor string
	HasNext   bool
}

// NewCycle is the insert input of the repo. Dates are already normalised by the caller (RULE-2, F11-02).
type NewCycle struct {
	ID, WorkspaceID, TeamID uuid.UUID
	Number                  int
	Name, Description       *string
	StartsAt, EndsAt        time.Time
	CooldownEndsAt          time.Time
	AutoCreated             bool
	CapacityUnit            CapacityUnit
	CreatedByID             *uuid.UUID
}

// Patch holds the fields an update may change; nil leaves a field alone.
type Patch struct {
	Name, Description *string
	StartsAt, EndsAt  *time.Time
	CooldownEndsAt    *time.Time
	CapacityUnit      *CapacityUnit
	// ClearName and ClearDescription set the column to NULL (a nil pointer alone keeps it).
	ClearName, ClearDescription bool
}
