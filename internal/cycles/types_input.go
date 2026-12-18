package cycles

import (
	"time"

	"github.com/google/uuid"
)

// Opt is an optional column value of a patch: Set false leaves the column alone, Set with a nil Val clears it.
type Opt[T any] struct {
	Set bool
	Val *T
}

// CreateInput is a create request. Dates are instants; the service normalises them to team-local midnight (RULE-2). CooldownEndsAt nil
// means ends_at plus the team's cooldown days.
type CreateInput struct {
	TeamID            uuid.UUID
	Name, Description *string
	StartsAt, EndsAt  time.Time
	CooldownEndsAt    *time.Time
}

// UpdateInput is a patch; unset fields stay.
type UpdateInput struct {
	Expected                         *int
	Name, Description                Opt[string]
	StartsAt, EndsAt, CooldownEndsAt *time.Time
	CapacityUnit                     *CapacityUnit
}

// Result is a written cycle.
type Result struct{ Cycle Cycle }

// TeamPolicy is what the settings say about one team: cycles.enabled, cycles.cooldown_days and the team time zone (RULE-1, RULE-2).
type TeamPolicy struct {
	Enabled      bool
	CooldownDays int
	Location     *time.Location
}
