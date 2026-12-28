package groups

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

const (
	entityGroup      = "Group"
	entityAssignment = "RoleAssignment"
)

func snap(g Group) map[string]any {
	return map[string]any{"v": 1, "group": map[string]any{"id": g.ID, "name": g.Name, "source": g.Source}}
}

func groupEvent(typ string, g Group, action string) events.Event {
	ver := g.Version
	return events.Event{Type: typ, Entity: events.EntityRef{Type: entityGroup, ID: g.ID, Version: &ver}, Payload: snap(g), Visibility: "internal",
		IdempotencyKey: events.IKVersion(g.ID, g.Version),
		Change:         &events.ChangeSpec{EntityType: entityGroup, Action: action, Channels: []string{"ws"}}}
}

func evCreated(g Group) events.Event { return groupEvent("group.created", g, "create") }

func evDeleted(g Group) events.Event { return groupEvent("group.deleted", g, "remove") }

func evUpdated(before, after Group) events.Event {
	e := groupEvent("group.updated", after, "update")
	from := map[string]any{}
	if before.Name != after.Name {
		from["name"] = before.Name
	}
	if !samePtr(before.Description, after.Description) {
		from["description"] = before.Description
	}
	e.UpdatedFrom = from
	return e
}

// evMember is group.member_added or group.member_removed; the key carries the user because one transaction can stage many.
func evMember(typ string, g Group, user uuid.UUID) events.Event {
	action := "update"
	return events.Event{Type: typ, Entity: events.EntityRef{Type: entityGroup, ID: g.ID}, Visibility: "internal",
		Payload:        map[string]any{"v": 1, "group_id": g.ID, "user_id": user},
		IdempotencyKey: g.ID.String() + ":" + user.String() + ":" + events.IKSync(0, 1),
		Change:         &events.ChangeSpec{EntityType: entityGroup, Action: action, Channels: []string{"ws"}}}
}

// RevokeReasonGroupArchived is the reason of a role_assignment.revoked staged by an archive (the catalogue enum names manual, member_removed and
// elevation_end only; open point reported with the unit).
const RevokeReasonGroupArchived = "group_archived"

func evRevoked(g Group, assignment uuid.UUID) events.Event {
	return events.Event{Type: "role_assignment.revoked", Entity: events.EntityRef{Type: entityAssignment, ID: assignment}, Visibility: "internal",
		Payload:        map[string]any{"v": 1, "assignment_id": assignment, "group_id": g.ID, "reason": RevokeReasonGroupArchived},
		IdempotencyKey: assignment.String() + ":" + events.IKSync(0, 1),
		Change:         &events.ChangeSpec{EntityType: entityAssignment, Action: "update", Channels: []string{"ws"}}}
}

func samePtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
