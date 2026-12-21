package publish

import (
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

func (e *evs) status(p Plan, typ string, s draft.Status, extra map[string]any, upd map[string]any) {
	n := p.Version
	ent := events.EntityRef{Type: "status", ID: s.ID, Version: &n}
	pl := map[string]any{"status": statusSnap(p.Workflow, s, p.Paused[s.ID])}
	for k, v := range extra {
		pl[k] = v
	}
	e.add(typ, ent, events.IKVersion(s.ID, n), pl, "status", upd, true)
}

// previous holds the old value of every changed attribute (updated_from of the catalogue).
func previous(c StatusChange, p Plan) map[string]any {
	out := map[string]any{}
	for _, f := range c.Fields {
		switch f {
		case "name":
			out[f] = draft.NameDefault(c.Old.NameI18n)
		case "description":
			out[f] = c.Old.DescriptionI18n
		case "category":
			out[f] = c.Old.Category
		case "color":
			out[f] = c.Old.Color
		case "customer_label":
			out[f] = c.Old.CustomerLabel
		case "system_key":
			out[f] = c.Old.SystemKey
		case "is_default":
			out[f] = c.Old.IsDefault
		case "sla_pause":
			out[f] = !p.Paused[c.New.ID]
		}
	}
	return out
}

func (e *evs) statuses(p Plan) {
	for _, s := range append(append([]draft.Status{}, p.StatusAdded...), p.StatusRevived...) {
		e.status(p, "status.created", s, nil, nil)
	}
	for _, c := range p.StatusUpdated {
		if len(c.Fields) > 0 {
			e.status(p, "status.updated", c.New, map[string]any{"changed": c.Fields}, previous(c, p))
		}
	}
	if p.Reordered {
		ent := events.EntityRef{Type: "workflow", ID: p.Workflow}
		e.add("status.reordered", ent, events.IKSync(0, 1), map[string]any{"workflow_id": p.Workflow, "order": p.Order}, "", nil, false)
	}
}
