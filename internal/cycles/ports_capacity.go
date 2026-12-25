package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// Bounds of the capacity operations. The row count is the contract maxItems; the value bound keeps the sum of a cycle inside cycles.capacity_total.
const (
	MaxCapacityRows  = 200
	MaxCapacityValue = 10000.0
	MaxTimeOffDays   = 99.9
	MaxNoteRunes     = 500
	// MaxCopyRows bounds one copy forward; a team above it is copied in part and the result says so.
	MaxCopyRows = MaxCapacityRows
)

// CapacityInput is one row of a put. Availability nil means 100; the row replaces the stored row of the member.
type CapacityInput struct {
	UserID       uuid.UUID
	Capacity     float64
	Availability *int
	TimeOffDays  float64
	Note         *string
}

// CapacityRow is one member_capacity row.
type CapacityRow struct {
	ID, UserID   uuid.UUID
	Capacity     float64
	Availability int
	TimeOffDays  float64
	Note         *string
	AutoCopied   bool
}

// MemberLoad is a capacity row with the open and completed load of the member in the unit of the cycle (primary assignee only, D-F11-3).
type MemberLoad struct {
	CapacityRow
	Planned, Completed float64
}

// CapacityReport is what the store knows of a cycle: the rows (at most MaxCapacityRows, by user id) and the totals over all rows and issues the caller sees.
type CapacityReport struct {
	Members                                        []MemberLoad
	CapacityTotal, PlannedTotal, UnassignedPlanned float64
}

// CapacityStatus is one row of the status list with RULE-17 applied.
type CapacityStatus struct {
	UserID                                 uuid.UUID
	Capacity, Effective, Planned, Complete float64
	Availability                           int
	TimeOffDays                            float64
	Over, AutoCopied                       bool
	Unit                                   CapacityUnit
}

// CapacityList is the CycleCapacityStatusList of the contract.
type CapacityList struct {
	Rows                                           []CapacityStatus
	CapacityTotal, PlannedTotal, UnassignedPlanned float64
}

// CapacityResult is the outcome of a put: the status after it and how many rows changed.
type CapacityResult struct {
	List    CapacityList
	Changed int
}

// CopyResult is the outcome of a copy forward.
type CopyResult struct {
	Copied    int
	Truncated bool
}

// CapacityStore is the member_capacity access. Every call runs on the querier of a tenant transaction and names the workspace.
type CapacityStore interface {
	// Eligible returns those of users that are active internal members of the workspace and members of the team.
	Eligible(ctx context.Context, q db.Querier, ws, team uuid.UUID, users []uuid.UUID) (map[uuid.UUID]bool, error)
	// Count is the number of rows of the cycle (a cycle holds at most MaxCapacityRows, the size of the contract list).
	Count(ctx context.Context, q db.Querier, ws, cycle uuid.UUID) (int, error)
	// Current returns the stored rows of the cycle for users.
	Current(ctx context.Context, q db.Querier, ws, cycle uuid.UUID, users []uuid.UUID) (map[uuid.UUID]CapacityRow, error)
	// Upsert writes rows (id is used on insert) and returns the stored row id per user.
	Upsert(ctx context.Context, q db.Querier, ws, cycle uuid.UUID, unit CapacityUnit, setBy *uuid.UUID, rows []CapacityRow) (map[uuid.UUID]uuid.UUID, error)
	// RefreshTotal sets cycles.capacity_total to the sum of the rows (a counter: version and updated_at rules of the cycle are untouched).
	RefreshTotal(ctx context.Context, q db.Querier, ws, cycle uuid.UUID) error
	// Report reads the rows and the load under the viewer predicate of actor (RULE-30).
	Report(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, c Cycle) (CapacityReport, error)
	// WorkingDays is workspace_regional.working_days (0 is Sunday); the default Monday to Friday when the workspace has no row.
	WorkingDays(ctx context.Context, q db.Querier, ws uuid.UUID) ([]int, error)
	// Previous is the latest live cycle of the team numbered below number.
	Previous(ctx context.Context, q db.Querier, ws, team uuid.UUID, number int) (uuid.UUID, bool, error)
	// Source reads the rows of the cycle whose member is still an active member of the team, at most limit.
	Source(ctx context.Context, q db.Querier, ws, from, team uuid.UUID, limit int) ([]CapacityRow, error)
	// InsertCopied inserts rows as auto_copied rows without set_by_id; a member that has a row is left alone. It returns the count inserted.
	InsertCopied(ctx context.Context, q db.Querier, ws, to uuid.UUID, unit CapacityUnit, rows []CapacityRow) (int, error)
}

// CapacitySetting resolves cycles.capacity_enabled for a team (RULE-17).
type CapacitySetting interface {
	Enabled(ctx context.Context, q db.Querier, ws, team uuid.UUID) (bool, error)
}
