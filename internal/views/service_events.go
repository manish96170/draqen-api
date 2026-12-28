package views

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

const (
	EventCreated         = "view.created"
	EventUpdated         = "view.updated"
	EventDeleted         = "view.deleted"
	EventRestored        = "view.restored"
	EventVersionRestored = "view.version_restored"
	RateCostCRUD         = 1
	entityView           = "View"
)

func created(v View) events.Event {
	return viewEvent(EventCreated, v, map[string]any{"v": 1, "view": viewBody(v, true)}, "create", auditForCreate(v))
}

func updated(v View, changed []string, versionID int, audit *events.AuditRow) events.Event {
	return viewEvent(EventUpdated, v, map[string]any{"v": 1, "view": viewBody(v, true), "changed": changed, "version_id": versionID}, "update", audit)
}

func deleted(v View) events.Event {
	return viewEvent(EventDeleted, v, map[string]any{"v": 1, "view_id": v.ID}, "remove", auditForDelete(v))
}

func restored(v View) events.Event {
	return viewEvent(EventRestored, v, map[string]any{"v": 1, "view": viewBody(v, false)}, "create", auditLog(EventRestored))
}

func versionRestored(v View, versionID int) events.Event {
	return viewEvent(EventVersionRestored, v, map[string]any{"v": 1, "view_id": v.ID, "version_id": versionID}, "update", auditLog(EventVersionRestored))
}

// revoked uses the catalogued view.updated name because no view.revoked event exists.
// It addresses only the former audience and carries no view content.
func revoked(before, after View) events.Event {
	e := viewEvent(EventUpdated, after, map[string]any{"v": 1, "view_id": after.ID, "revoked": true}, "remove", nil)
	e.Audience, e.Scope = viewAudience(before), events.Scope{TeamID: before.TeamID}
	e.IdempotencyKey += ":revoke"
	e.Change = nil
	return e
}

func viewEvent(typ string, v View, body map[string]any, action string, audit *events.AuditRow) events.Event {
	ver := v.Version
	ent := events.EntityRef{Type: entityView, ID: v.ID, Version: &ver}
	if audit != nil {
		audit.Target = ent
	}
	return events.Event{Type: typ, Entity: ent, Scope: events.Scope{TeamID: v.TeamID}, Audience: viewAudience(v), Payload: body,
		IdempotencyKey: events.IKVersion(v.ID, v.Version), Audit: audit, Change: &events.ChangeSpec{EntityType: entityView, Action: action, Channels: []string{"ws"}}}
}

func viewBody(v View, detail bool) map[string]any {
	body := map[string]any{"id": v.ID, "name": v.Name, "entity_type": v.Entity, "scope": v.Scope, "owner_id": v.OwnerID, "version": v.Version}
	if v.TeamID != [16]byte{} {
		body["team_id"] = v.TeamID
	}
	if detail {
		body["filter"] = v.Filter
		body["display"] = v.Display
	}
	return body
}

func viewAudience(v View) events.Audience {
	switch v.Scope {
	case ScopePersonal:
		return events.Audience{UserIDs: []uuid.UUID{v.OwnerID}}
	case ScopeTeam:
		return events.Audience{TeamIDs: []uuid.UUID{v.TeamID}}
	default:
		return events.Audience{Internal: true}
	}
}

func auditForCreate(v View) *events.AuditRow {
	if v.Scope == ScopePersonal {
		return nil
	}
	return auditLog(EventCreated)
}
func auditForDelete(v View) *events.AuditRow {
	if v.Scope == ScopePersonal {
		return nil
	}
	return auditLog(EventDeleted)
}
func auditLog(action string) *events.AuditRow {
	return &events.AuditRow{Action: action, Level: "log", Outcome: "success", Details: map[string]any{"category": "data"}}
}
