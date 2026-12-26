package cycles

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

// CapacityStatusDTO is the CycleCapacityStatus of the contract.
type CapacityStatusDTO struct {
	UserID            uuid.UUID    `json:"user_id"`
	Capacity          float64      `json:"capacity"`
	AvailabilityPct   int          `json:"availability_pct"`
	TimeOffDays       float64      `json:"time_off_days"`
	EffectiveCapacity float64      `json:"effective_capacity"`
	Planned           float64      `json:"planned"`
	Completed         float64      `json:"completed"`
	OverCapacity      bool         `json:"over_capacity"`
	AutoCopied        bool         `json:"auto_copied"`
	Unit              CapacityUnit `json:"unit"`
}

// CapacityListDTO is the CycleCapacityStatusList of the contract.
type CapacityListDTO struct {
	Rows              []CapacityStatusDTO `json:"rows"`
	CapacityTotal     float64             `json:"capacity_total"`
	PlannedTotal      float64             `json:"planned_total"`
	UnassignedPlanned float64             `json:"unassigned_planned"`
}

func capacityDTO(l CapacityList) CapacityListDTO {
	out := CapacityListDTO{Rows: make([]CapacityStatusDTO, 0, len(l.Rows)), CapacityTotal: l.CapacityTotal, PlannedTotal: l.PlannedTotal,
		UnassignedPlanned: l.UnassignedPlanned}
	for _, r := range l.Rows {
		out.Rows = append(out.Rows, CapacityStatusDTO{UserID: r.UserID, Capacity: r.Capacity, AvailabilityPct: r.Availability, TimeOffDays: r.TimeOffDays,
			EffectiveCapacity: r.Effective, Planned: r.Planned, Completed: r.Complete, OverCapacity: r.Over, AutoCopied: r.AutoCopied, Unit: r.Unit})
	}
	return out
}

// capacityRowBody is one row of the put; capacity is a pointer so that a missing value is told from zero.
type capacityRowBody struct {
	UserID          uuid.UUID `json:"user_id"`
	Capacity        *float64  `json:"capacity"`
	AvailabilityPct *int      `json:"availability_pct"`
	TimeOffDays     float64   `json:"time_off_days"`
	Note            *string   `json:"note"`
}

type capacityBody struct {
	Rows *[]capacityRowBody `json:"rows"`
}

// readCapacity binds the put body; a missing rows array or a row without capacity is a validation problem.
func readCapacity(r *router.Request) ([]CapacityInput, error) {
	var b capacityBody
	if err := r.Bind(&b); err != nil {
		return nil, err
	}
	if b.Rows == nil {
		return nil, invalid("rows", "required", "rows is required.")
	}
	if len(*b.Rows) > MaxCapacityRows {
		return nil, invalid("rows", "too_many", "A request holds at most 200 rows.")
	}
	out := make([]CapacityInput, len(*b.Rows))
	for i, row := range *b.Rows {
		if row.Capacity == nil {
			return nil, mapErr(rowErr(i, "capacity", "required", "capacity is required."))
		}
		out[i] = CapacityInput{UserID: row.UserID, Capacity: *row.Capacity, Availability: row.AvailabilityPct, TimeOffDays: row.TimeOffDays, Note: row.Note}
	}
	return out, nil
}
