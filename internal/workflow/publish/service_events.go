package publish

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// publishCtx marks every event of the publish with origin.type "publish" (the version id rides as ref_id); the actor stays the one who published.
func publishCtx(ctx context.Context, ref uuid.UUID) context.Context {
	m := *reqctx.MetaFrom(ctx)
	m.Clock = clock.From(ctx)
	m.Origin = reqctx.Origin{Type: "publish", RefID: ref}
	return reqctx.WithMeta(ctx, &m)
}

// evs collects the events of one publish in staging order.
type evs []events.Event

// add builds one catalogue event with the audit row when the catalogue marks the type AU and a change_log row when change names an entity type.
func (e *evs) add(typ string, ent events.EntityRef, ik string, payload map[string]any, change string, upd map[string]any, audit bool) {
	payload["v"] = 1
	ev := events.Event{Type: typ, Entity: ent, Payload: payload, IdempotencyKey: ik, UpdatedFrom: upd}
	if audit {
		ev.Audit = &events.AuditRow{Action: typ, Outcome: "success", Level: "log", Target: ent, Details: map[string]any{"category": "config"}}
	}
	if change != "" {
		ev.Change = &events.ChangeSpec{EntityType: change, Action: changeAction(typ), Channels: []string{"ws"}}
	}
	*e = append(*e, ev)
}

func changeAction(typ string) string {
	switch typ {
	case "status.created", "gate.created":
		return "create"
	case "gate.deleted":
		return "remove"
	}
	return "update"
}

func statusSnap(wf uuid.UUID, s draft.Status, paused bool) map[string]any {
	return map[string]any{"id": s.ID, "workflow_id": wf, "name": draft.NameDefault(s.NameI18n), "name_i18n": s.NameI18n, "category": s.Category,
		"color": s.Color, "pauses_sla": paused, "is_default": s.IsDefault, "is_duplicate": s.SystemKey == "duplicate", "sort_key": s.SortKey}
}

// Events lists the events of F06 5 and 8.4 step 5 for a plan, in staging order: workflow.updated, status.created|updated|reordered,
// transition.updated and gate.*.
func Events(p Plan) []events.Event {
	var e evs
	e.workflow(p)
	e.statuses(p)
	e.transitions(p)
	e.gates(p)
	return e
}

// emit stages the events after every row is written (audit.write is lock-order step 6); they carry origin publish.
func emit(ctx context.Context, u events.Emitter, p Plan) error {
	ctx = publishCtx(ctx, p.Workflow)
	for _, ev := range Events(p) {
		if err := u.Emit(ctx, ev); err != nil {
			return err
		}
	}
	return nil
}

func (e *evs) workflow(p Plan) {
	if !p.MetaChanged {
		return
	}
	n := p.Version
	ent := events.EntityRef{Type: "workflow", ID: p.Workflow, Version: &n}
	pl := map[string]any{"workflow": map[string]any{"id": p.Workflow, "name": draft.NameDefault(p.Meta.NameI18n), "name_i18n": p.Meta.NameI18n}, "changed": []string{"name"}}
	e.add("workflow.updated", ent, events.IKVersion(p.Workflow, n), pl, "workflow", nil, true)
}
