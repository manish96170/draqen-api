package settings

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

var jsonNull = json.RawMessage("null")

func orNull(v json.RawMessage) json.RawMessage {
	if len(v) == 0 {
		return jsonNull
	}
	return v
}

// audit.write accepts ids and enums only (06 12.2), so the audit row names the setting row (target) and the audit category, never a value; the event
// carries the key. emit stages one catalogue event of the setting row on the unit of tx. The key is idempotent per (row, version); sensitive keys never put old
// or new into the payload or the audit row (events addenda 03).
func emit(ctx context.Context, tx db.Tx, ws uuid.UUID, def *Def, typ string, s Source, id uuid.UUID, ver int, p map[string]any, action string) error {
	p["v"], p["key"], p["scope_type"], p["scope_id"] = 1, string(def.Key), s.Scope, s.ID
	ch := "ws"
	sc := events.Scope{}
	switch s.Scope {
	case ScopeUser:
		ch, sc.UserID = "user", s.ID
	case ScopeTeam:
		sc.TeamID = s.ID
	}
	level, cat := "log", "config"
	if def.Sensitive {
		level, cat = "security", "security"
	}
	v := ver
	ent := events.EntityRef{Type: "setting", ID: id, Key: string(def.Key), Version: &v}
	return events.From(tx).Emit(ctx, events.Event{
		Type: typ, Entity: ent, Scope: sc, Payload: p, IdempotencyKey: events.IKVersion(id, ver),
		Audit:  &events.AuditRow{Action: typ, Outcome: "success", Level: level, Target: ent, Details: map[string]any{"category": cat}},
		Change: &events.ChangeSpec{EntityType: "setting", Action: action, Channels: []string{ch}},
	})
}

func (e *Engine) emitUpdated(ctx context.Context, tx db.Tx, ws uuid.UUID, def *Def, s Source, id uuid.UUID, ver int, old, nw json.RawMessage) error {
	p := map[string]any{}
	if def.Sensitive {
		p["changed"] = true
	} else {
		p["old"], p["new"] = orNull(old), orNull(nw)
	}
	action := "update"
	if nw == nil {
		action = "remove"
	}
	return emit(ctx, tx, ws, def, "setting.updated", s, id, ver, p, action)
}

func (e *Engine) emitLock(ctx context.Context, tx db.Tx, ws uuid.UUID, def *Def, s Source, id uuid.UUID, ver int, locked bool, ignored int) error {
	typ, p := "setting.unlocked", map[string]any{}
	if locked {
		typ, p["ignored_override_count"] = "setting.locked", ignored
	}
	return emit(ctx, tx, ws, def, typ, s, id, ver, p, "update")
}
