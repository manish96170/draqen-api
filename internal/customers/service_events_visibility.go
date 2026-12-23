package customers

import (
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

func rawOrNull(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return json.RawMessage(b)
}

// VisibilityChange is the input of customer.visibility_changed at customer scope. The catalogue orders it by customer (ordering C) and Emit refuses an event
// whose Scope.CustomerID is nil, so only the customer scope can be built.
// workspace and team scope: pending the catalogue ordering rule (QD-7).
type VisibilityChange struct {
	CustomerID       uuid.UUID
	Mode             *string
	FilterChanged    bool
	HideLabelID      *uuid.UUID
	AssigneeDisplay  *string
	SettingsChanged  []string
	AffectedEstimate int
}

// EventVisibilityChanged is customer.visibility_changed (IK N, security audit).
func EventVisibilityChanged(v VisibilityChange) events.Event {
	p := map[string]any{"scope": "customer", "customer_id": v.CustomerID, "mode": v.Mode, "filter_changed": v.FilterChanged, "hide_label_id": v.HideLabelID,
		"assignee_display": v.AssigneeDisplay, "affected_estimate": v.AffectedEstimate, "settings_changed": nonNilStrings(v.SettingsChanged)}
	e := internalEvent(evVisibility, events.EntityRef{Type: EntityType, ID: v.CustomerID}, v.CustomerID, v.CustomerID.String()+":"+events.IKSync(0, 1), p)
	return withChange(withAudit(e, "security", "security", nil), EntityType, "update")
}
