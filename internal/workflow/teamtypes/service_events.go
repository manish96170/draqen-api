package teamtypes

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// emitChange stages the event of one written row: team_enabled for a new or re-enabled row, team_disabled for a disabled one and
// team_updated when the workflow, template, SLA policy or position of a row that stays as it was (enabled or disabled) changed.
func (s *Service) emitChange(ctx context.Context, tx db.Tx, team uuid.UUID, c change) error {
	typ := c.Row.IssueTypeID
	switch {
	case c.Row.Enabled && (c.Old == nil || !c.Old.Enabled):
		return s.emit(ctx, tx, "issue_type.team_enabled", team, c, nil)
	case !c.Row.Enabled && c.Old != nil && c.Old.Enabled:
		return s.emitOff(ctx, tx, team, typ)
	case c.Old != nil && c.Row.Enabled:
		from := map[string]any{"workflow_id": c.Old.WorkflowID, "default_template_id": c.Old.DefaultTemplateID, "sla_policy_id": c.Old.SLAPolicyID, "position": c.Old.Position}
		return s.emit(ctx, tx, "issue_type.team_updated", team, c, from)
	}
	return nil
}

func (s *Service) emit(ctx context.Context, tx db.Tx, typeName string, team uuid.UUID, c change, from map[string]any) error {
	typ := c.Row.IssueTypeID
	return s.d.Emit.Emit(ctx, tx, events.Event{
		Type: typeName, Entity: typeEntity(typ), Scope: events.Scope{TeamID: team},
		Payload: map[string]any{"v": 1, "type_id": typ, "team_id": team, "workflow_id": c.Row.WorkflowID,
			"default_template_id": c.Row.DefaultTemplateID, "sla_policy_id": c.Row.SLAPolicyID, "position": c.Row.Position},
		UpdatedFrom:    from,
		IdempotencyKey: typ.String() + ":" + team.String() + ":" + events.IKSync(0, 1),
		Audit:          audit(typeName, typ),
	})
}
