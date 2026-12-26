package cycles

import (
	"fmt"
	"math"

	"github.com/google/uuid"
)

func rowErr(i int, field, code, msg string) *FieldError {
	return &FieldError{Path: fmt.Sprintf("rows[%d].%s", i, field), Code: code, Message: msg}
}

// checkCapacityRows validates and normalises a put before anything is read: the row count, a user at most once, finite values inside their bounds,
// two decimals for capacity and one for time off, a trimmed note. It returns a copy; the input is never changed.
func checkCapacityRows(in []CapacityInput) ([]CapacityInput, error) {
	if len(in) > MaxCapacityRows {
		return nil, &FieldError{Path: "rows", Code: "too_many", Message: "A request holds at most 200 rows."}
	}
	out := make([]CapacityInput, 0, len(in))
	seen := make(map[uuid.UUID]bool, len(in))
	for i, r := range in {
		switch {
		case r.UserID == uuid.Nil:
			return nil, rowErr(i, "user_id", "required", "user_id is required.")
		case seen[r.UserID]:
			return nil, rowErr(i, "user_id", "duplicate", "A member appears once per request.")
		case math.IsNaN(r.Capacity) || math.IsInf(r.Capacity, 0) || r.Capacity < 0 || r.Capacity > MaxCapacityValue:
			return nil, rowErr(i, "capacity", "out_of_range", "capacity is a number from 0 to 10000.")
		case math.IsNaN(r.TimeOffDays) || math.IsInf(r.TimeOffDays, 0) || r.TimeOffDays < 0 || r.TimeOffDays > MaxTimeOffDays:
			return nil, rowErr(i, "time_off_days", "out_of_range", "time_off_days is a number from 0 to 99.9.")
		case r.Availability != nil && (*r.Availability < 0 || *r.Availability > 100):
			return nil, rowErr(i, "availability_pct", "out_of_range", "availability_pct is from 0 to 100.")
		}
		seen[r.UserID] = true
		note, err := cleanText(fmt.Sprintf("rows[%d].note", i), MaxNoteRunes, r.Note, true)
		if err != nil {
			return nil, err
		}
		avail := 100
		if r.Availability != nil {
			avail = *r.Availability
		}
		out = append(out, CapacityInput{UserID: r.UserID, Capacity: round2(r.Capacity), Availability: &avail, TimeOffDays: round1(r.TimeOffDays), Note: note})
	}
	return out, nil
}

func userIDs(in []CapacityInput) []uuid.UUID {
	ids := make([]uuid.UUID, len(in))
	for i, r := range in {
		ids[i] = r.UserID
	}
	return ids
}

func sameNote(a, b *string) bool { return sameText(a, b) }

// changedRows are the rows that differ from the stored ones; a stored row copied forward counts as changed (the edit clears auto_copied).
func changedRows(in []CapacityInput, old map[uuid.UUID]CapacityRow) []CapacityInput {
	var out []CapacityInput
	for _, r := range in {
		o, ok := old[r.UserID]
		if !ok || o.AutoCopied || o.Capacity != r.Capacity || o.Availability != *r.Availability || o.TimeOffDays != r.TimeOffDays || !sameNote(o.Note, r.Note) {
			out = append(out, r)
		}
	}
	return out
}
