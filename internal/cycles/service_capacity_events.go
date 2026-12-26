package cycles

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

const entityCapacity = "MemberCapacity"

// evCapacity is one capacity.updated event per changed row (events.md 3.9); previous is null for a row that did not exist. The unit enum of the catalogue
// lists points and hours: a cycle in issues sends issues (request R-F11-13 to extend the enum).
func evCapacity(c Cycle, changed []CapacityInput, old map[uuid.UUID]CapacityRow, ids map[uuid.UUID]uuid.UUID) []events.Event {
	out := make([]events.Event, 0, len(changed))
	for _, in := range changed {
		row := ids[in.UserID]
		var prev any
		action := "create"
		if o, ok := old[in.UserID]; ok {
			prev, action = o.Capacity, "update"
		}
		ent := events.EntityRef{Type: entityCapacity, ID: row}
		out = append(out, events.Event{
			Type: "capacity.updated", Entity: ent, Scope: events.Scope{TeamID: c.TeamID, UserID: in.UserID},
			Payload:        map[string]any{"v": 1, "cycle_id": c.ID, "user_id": in.UserID, "capacity": in.Capacity, "previous": prev, "unit": string(c.CapacityUnit)},
			IdempotencyKey: row.String() + ":" + events.IKSync(0, 1),
			Audit:          &events.AuditRow{Action: "capacity.updated", Outcome: "success", Level: "log", Target: ent, Details: map[string]any{"category": "data", "cycle_id": c.ID}},
			Change:         &events.ChangeSpec{EntityType: "member_capacity", Action: action, Channels: []string{"ws"}},
		})
	}
	return out
}
