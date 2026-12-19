package cycles

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

const entityCycle = "Cycle"

// snap is the CycleSnap of the catalogue (events.md): the cycle without its counters beyond scope and completed scope.
func snap(c Cycle, now State) map[string]any {
	m := map[string]any{"id": c.ID, "team_id": c.TeamID, "number": c.Number, "starts_at": c.StartsAt, "ends_at": c.EndsAt,
		"cooldown_ends_at": c.CooldownEndsAt, "state": string(now), "scope": c.Counters.Scope, "completed_scope": c.Counters.Completed, "version": c.Version}
	if c.Name != nil {
		m["name"] = *c.Name
	}
	return m
}

func base(typ string, c Cycle, body map[string]any, action string) events.Event {
	ver := c.Version
	ent := events.EntityRef{Type: entityCycle, ID: c.ID, Version: &ver}
	return events.Event{
		Type: typ, Entity: ent, Scope: events.Scope{TeamID: c.TeamID}, Payload: body, IdempotencyKey: events.IKVersion(c.ID, c.Version),
		Audit:  &events.AuditRow{Action: typ, Outcome: "success", Level: "log", Target: ent, Details: map[string]any{"category": "data"}},
		Change: &events.ChangeSpec{EntityType: entityCycle, Action: action, Channels: []string{"ws"}},
	}
}

func evCreated(c Cycle, source string) []events.Event {
	return []events.Event{base("cycle.created", c, map[string]any{"v": 1, "cycle": snap(c, c.State), "source": source}, "create")}
}

func evDeleted(c Cycle) []events.Event {
	return []events.Event{base("cycle.deleted", c, map[string]any{"v": 1, "cycle_id": c.ID}, "remove")}
}

// evUpdated is the cycle.updated event of one patch with the names of the changed fields (updated_from).
func evUpdated(before, after Cycle, changed []string) []events.Event {
	e := base("cycle.updated", after, map[string]any{"v": 1, "cycle": snap(after, after.State)}, "update")
	from := map[string]any{}
	for _, f := range changed {
		from[f] = fieldOf(before, f)
	}
	e.UpdatedFrom = from
	return []events.Event{e}
}

func fieldOf(c Cycle, f string) any {
	switch f {
	case "name":
		return c.Name
	case "description":
		return c.Description
	case "starts_at":
		return c.StartsAt
	case "ends_at":
		return c.EndsAt
	case "cooldown_ends_at":
		return c.CooldownEndsAt
	case "capacity_unit":
		return string(c.CapacityUnit)
	}
	return nil
}

// stage emits evs on the unit of tx; the catalogue orders every cycle.* event per team (ordering T) and each event carries the team.
func (s *Cycles) stage(ctx context.Context, tx db.Tx, evs []events.Event) error {
	for _, e := range evs {
		if err := s.events.Emit(ctx, tx, e); err != nil {
			return err
		}
	}
	return nil
}
