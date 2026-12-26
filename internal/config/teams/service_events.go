package teams

import (
	"github.com/manish96170/draqen-api/internal/platform/events"
)

const entityTeam = "Team"

func snap(t Team) map[string]any {
	m := map[string]any{"id": t.ID, "key": t.Key, "name": t.Name, "is_private": t.IsPrivate}
	for k, v := range map[string]*string{"icon": t.Icon, "color": t.Color} {
		if v != nil {
			m[k] = *v
		}
	}
	if t.ParentTeamID != nil {
		m["parent_team_id"] = *t.ParentTeamID
	}
	return m
}

func base(typ string, t Team, payload map[string]any, action string) events.Event {
	ver := t.Version
	ent := events.EntityRef{Type: entityTeam, ID: t.ID, Key: t.Key, Version: &ver}
	level := "log"
	if typ == "team.key_changed" {
		level = "security"
	}
	return events.Event{Type: typ, Entity: ent, Scope: events.Scope{TeamID: t.ID}, Payload: payload, Visibility: "internal",
		IdempotencyKey: events.IKVersion(t.ID, t.Version),
		Audit:          &events.AuditRow{Action: typ, Outcome: "success", Level: level, Target: ent, Details: map[string]any{"category": "config"}},
		Change:         &events.ChangeSpec{EntityType: entityTeam, Action: action, Channels: []string{"ws"}}}
}

func evCreated(t Team) events.Event {
	p := snap(t)
	p["v"] = 1
	return base("team.created", t, p, "create")
}

func evUpdated(before, after Team, changed []string) events.Event {
	p := snap(after)
	p["v"] = 1
	e := base("team.updated", after, p, "update")
	from := map[string]any{}
	for _, f := range changed {
		from[f] = fieldOf(before, f)
	}
	e.UpdatedFrom = from
	return e
}

func evKeyChanged(after Team, from string, redirected int64) events.Event {
	return base("team.key_changed", after, map[string]any{"v": 1, "from_key": from, "to_key": after.Key, "redirected_issue_count": redirected}, "update")
}

func fieldOf(t Team, f string) any {
	switch f {
	case "name":
		return t.Name
	case "description":
		return t.Description
	case "icon":
		return t.Icon
	case "color":
		return t.Color
	}
	return nil
}
