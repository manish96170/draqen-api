package customers

import (
	"context"
	"encoding/json"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// visSnapshot is one side of the RULE-52 audit payload: settings only (ids, enums, the filter document), never a secret or a customer value.
func visSnapshot(c Customer) json.RawMessage {
	var f any
	if len(c.VisibilityFilter) > 0 {
		_ = json.Unmarshal(c.VisibilityFilter, &f)
	}
	b, _ := json.Marshal(map[string]any{"visibility_mode": c.VisibilityMode, "visibility_filter": f, "hide_label_id": c.HideLabelID, "assignee_display": c.AssigneeDisplay})
	return b
}

// auditSettings writes the before and after of a visibility change to audit_payloads (security level) in the transaction. The events unit's AuditRow has
// no before/after yet (lane A), so the row is written here through audit.WritePayload; the event's own audit row stays the sync-ordered marker.
// The idempotency id derives from the customer and the new version, so a retried transaction writes it once.
func (s *Service) auditSettings(ctx context.Context, tx db.Querier, old, next Customer) error {
	id := audit.IdempotencyID(old.WorkspaceID, "", evVisibility+":"+itoa(old.Version+1), old.ID)
	_, err := audit.WritePayload(ctx, tx, audit.Entry{ID: id, Action: evVisibility + ".settings", Level: "security", Outcome: "success", TargetType: EntityType,
		TargetID: old.ID, Meta: map[string]any{"category": "security"}, Before: visSnapshot(old), After: visSnapshot(next)})
	return err
}
