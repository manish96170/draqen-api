package fieldcfg

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

func emitPlan(ctx context.Context, u *events.Unit, p Plan) error {
	now := clock.From(ctx).Now().UTC()
	for _, group := range [][]Change{p.Delete, p.Update, p.Insert} {
		for _, c := range group {
			r := c.New
			if r == nil {
				r = c.Old
			}
			ent := events.EntityRef{Type: "field_config", ID: c.ID, Key: r.Field}
			sc := ScopeRef{Scope: scopeOf(r)}
			sc.Team, sc.IssueType = r.Team, r.IssueType
			ev := events.Event{Type: "field_config.updated", Entity: ent, OccurredAt: now,
				Payload:        map[string]any{"v": 1, "scope": sc, "field_key": r.Field, "changes": changes(c)},
				IdempotencyKey: events.IKAudit(c.ID.String(), events.SyncPlaceholder),
				Audit:          &events.AuditRow{Action: "field_config.updated", Outcome: "success", Level: "log", Target: ent, Details: map[string]any{"category": "config"}}}
			if err := u.Emit(ctx, ev); err != nil {
				return err
			}
		}
	}
	return nil
}

func scopeOf(r *Row) string {
	return [4]string{"workspace", "team", "issue_type", "team_type"}[r.Level()]
}

// changes lists the attributes that differ, new value or null (a reset has all attributes null). Values only, no secrets live here.
func changes(c Change) map[string]any {
	out := map[string]any{}
	a, b := rowMap(c.Old), rowMap(c.New)
	for k, v := range a {
		if x, ok := b[k]; !ok || fmt.Sprint(x) != fmt.Sprint(v) {
			out[k] = b[k]
		}
	}
	for k, v := range b {
		if _, ok := a[k]; !ok {
			out[k] = v
		}
	}
	return out
}

func rowMap(r *Row) map[string]any {
	m := map[string]any{}
	if r == nil {
		return m
	}
	raw, _ := json.Marshal(r)
	_ = json.Unmarshal(raw, &m)
	delete(m, "field")
	delete(m, "team")
	delete(m, "issue_type")
	return m
}
