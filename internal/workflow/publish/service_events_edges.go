package publish

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

func edgeEnds(t draft.Transition) map[string]any {
	return map[string]any{"from_status_id": t.FromStatusID, "to_status_id": t.ToStatusID}
}

// allowed lists the allow subjects of an edge (the catalogue payload "allowed {role_ids, group_ids}").
func allowed(t draft.Transition) map[string][]uuid.UUID {
	out := map[string][]uuid.UUID{"role_ids": {}, "group_ids": {}}
	for _, s := range t.ACL {
		if s.Effect != "allow" {
			continue
		}
		if s.RoleID != nil {
			out["role_ids"] = append(out["role_ids"], *s.RoleID)
		}
		if s.GroupID != nil {
			out["group_ids"] = append(out["group_ids"], *s.GroupID)
		}
	}
	return out
}

func (e *evs) transition(p Plan, t draft.Transition, removed bool) {
	gates := make([]uuid.UUID, 0, len(t.Gates))
	comment := false
	for _, g := range t.Gates {
		gates = append(gates, g.ID)
		comment = comment || g.GateType == "comment_required"
	}
	pl := edgeEnds(t)
	pl["workflow_id"], pl["allowed"], pl["gate_ids"], pl["required_comment"], pl["removed"] = p.Workflow, allowed(t), gates, comment, removed
	n := p.Version
	ent := events.EntityRef{Type: "workflow_transition", ID: t.ID, Version: &n}
	ik := events.IKAudit(t.ID.String(), t.ToStatusID.String(), events.SyncPlaceholder)
	e.add("transition.updated", ent, ik, pl, "workflow_transition", nil, true)
}

func (e *evs) transitions(p Plan) {
	seen := map[uuid.UUID]bool{}
	for _, group := range [][]draft.Transition{p.TransAdded, p.TransUpdated, p.ACLReplaced} {
		for _, t := range group {
			if !seen[t.ID] {
				seen[t.ID] = true
				e.transition(p, t, false)
			}
		}
	}
	for _, t := range p.TransRemoved {
		e.transition(p, t, true)
	}
}

func (e *evs) gate(p Plan, typ string, g draft.Gate) {
	n := p.Version
	ent := events.EntityRef{Type: "workflow_gate", ID: g.ID, Version: &n}
	snap := map[string]any{"id": g.ID, "type": g.GateType, "config": g.Config, "message_i18n": g.MessageI18n, "is_enabled": g.IsEnabled,
		"transition": map[string]any{"id": g.TransitionID}}
	e.add(typ, ent, events.IKVersion(g.ID, n), map[string]any{"gate": snap}, "", nil, true)
}

func (e *evs) gates(p Plan) {
	for _, s := range []struct {
		typ   string
		gates []draft.Gate
	}{{"gate.created", p.GatesAdded}, {"gate.updated", p.GatesUpdated}, {"gate.deleted", p.GatesRemoved}} {
		for _, g := range s.gates {
			e.gate(p, s.typ, g)
		}
	}
}
