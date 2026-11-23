package events

import (
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// changeRow is one change_log row under construction: one per (entity type, entity id) per transaction (RULE-12).
type changeRow struct {
	entityType string
	id         uuid.UUID
	action     string
	channels   []string
	scope      Scope
	audience   Audience
}

// mergeAction: last action wins, except that an update after a create stays a create (create+update = create, update+remove = remove).
func mergeAction(prev, next string) string {
	if prev == "create" && next == "update" {
		return "create"
	}
	return next
}

func (u *Unit) stageChange(ev Event) {
	c := ev.Change
	for _, r := range u.changes {
		if r.entityType == c.EntityType && r.id == ev.Entity.ID {
			r.action = mergeAction(r.action, c.Action)
			r.channels = union(r.channels, c.Channels)
			r.scope, r.audience = ev.Scope, cloneAudience(ev.Audience)
			return
		}
	}
	u.changes = append(u.changes, &changeRow{c.EntityType, ev.Entity.ID, c.Action, union(nil, c.Channels), ev.Scope, cloneAudience(ev.Audience)})
}

func union(a, b []string) []string {
	out := append([]string{}, a...)
	for _, s := range b {
		dup := false
		for _, o := range out {
			dup = dup || o == s
		}
		if !dup {
			out = append(out, s)
		}
	}
	return out
}

func cloneAudience(a Audience) Audience {
	return Audience{a.Internal, append([]uuid.UUID(nil), a.UserIDs...), append([]uuid.UUID(nil), a.TeamIDs...), append([]uuid.UUID(nil), a.Customers...)}
}

const changeSQL = `INSERT INTO change_log (workspace_id, sync_id, seq, entity_type, entity_id, action, scope, audience, channels)
 VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb, $9)`

func (u *Unit) queueChanges(b *pgx.Batch, syncID int64) error {
	for i, r := range u.changes {
		sc, err := encode(scopeMap(r.scope))
		if err != nil {
			return err
		}
		au, err := encode(audienceMap(r.audience))
		if err != nil {
			return err
		}
		b.Queue(changeSQL, u.ws, syncID, i, r.entityType, r.id, r.action, string(sc), string(au), append([]string{}, r.channels...))
	}
	return nil
}
