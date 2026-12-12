package releases

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

const entityRelease = "release"

// payload is the catalogued release body built from the version row (events.md 3.10).
func payload(v Version) map[string]any {
	rel := map[string]any{"id": v.ID, "name": v.Name, "state": string(v.State), "progress_pct": ProgressPct(v.Counters)}
	if v.TeamID != nil {
		rel["team_id"] = *v.TeamID
	}
	if v.ProjectID != nil {
		rel["project_id"] = *v.ProjectID
	}
	if v.ReleaseDate != nil {
		rel["release_date"] = v.ReleaseDate.Format(dateLayout)
	}
	return map[string]any{"v": 1, "release": rel}
}

func base(typ string, v Version, body map[string]any) events.Event {
	ver := v.Version
	ent := events.EntityRef{Type: entityRelease, ID: v.ID, Version: &ver}
	return events.Event{
		Type: typ, Entity: ent, Scope: scopeOf(v), Payload: body, IdempotencyKey: events.IKVersion(v.ID, v.Version),
		Audit:  &events.AuditRow{Action: typ, Outcome: "success", Level: "log", Target: ent, Details: map[string]any{"category": "data"}},
		Change: &events.ChangeSpec{EntityType: "Release", Action: "update", Channels: []string{"ws"}},
	}
}

// scopeOf routes by team: the catalogue orders release events per team (ordering T), so only team versions carry a scope today.
func scopeOf(v Version) events.Scope {
	if v.TeamID == nil {
		return events.Scope{}
	}
	return events.Scope{TeamID: *v.TeamID}
}

func evCreated(v Version) []events.Event {
	e := base("release.created", v, payload(v))
	e.Change.Action = "create"
	return []events.Event{e}
}

func evDeleted(v Version) []events.Event {
	e := base("release.deleted", v, map[string]any{"v": 1, "release_id": v.ID})
	e.Change.Action = "remove"
	return []events.Event{e}
}

// evUpdated lists the release.updated, release.state_changed and release.released events of one patch (RULE-24).
func evUpdated(before, after Version, changed []string, released bool, at time.Time) []events.Event {
	var out []events.Event
	if len(changed) > 0 {
		p := payload(after)
		p["changed"] = changed
		out = append(out, base("release.updated", after, p))
	}
	if before.State != after.State {
		out = append(out, base("release.state_changed", after, map[string]any{"v": 1, "from": string(before.State), "to": string(after.State)}))
	}
	if released {
		out = append(out, base("release.released", after, map[string]any{"v": 1, "released_at": at.UTC(), "issue_count": after.Counters.Issues,
			"unresolved_count": after.Counters.Unresolved}))
	}
	return out
}

// stage emits evs on the unit of tx. The catalogue orders every release.* event per team (ordering T) and the platform refuses such an event
// without Scope.TeamID, so a workspace or project version cannot stage its events yet (OPEN, PR body: the catalogue must name another ordering
// scope for these types). Its audit rows are still written, one per action, so the change is traceable.
func (s *Versions) stage(ctx context.Context, tx db.Tx, v Version, evs []events.Event) error {
	for _, e := range evs {
		if v.TeamID != nil {
			if err := s.Events.Emit(ctx, tx, e); err != nil {
				return err
			}
			continue
		}
		if e.Audit == nil {
			continue
		}
		if err := s.Events.AuditOnly(ctx, tx, *e.Audit); err != nil {
			return err
		}
	}
	return nil
}
