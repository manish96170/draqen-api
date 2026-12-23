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

// VisibilityChange is the input of customer.visibility_changed. Scope is customer, workspace or team (F14 addendum B); a workspace or team change names the
// workspace as the entity. Optional fields are left out when nil.
type VisibilityChange struct {
	Scope            string
	WorkspaceID      uuid.UUID
	CustomerID       *uuid.UUID
	TeamID           *uuid.UUID
	Mode             *string
	FilterChanged    bool
	HideLabelID      *uuid.UUID
	AssigneeDisplay  *string
	SettingsChanged  []string
	AffectedEstimate int
}

// EventVisibilityChanged is customer.visibility_changed (IK N, security audit). The key names the entity and the team, so two scopes of one transaction differ.
func EventVisibilityChanged(v VisibilityChange) events.Event {
	ent, cust, key := events.EntityRef{Type: "workspace", ID: v.WorkspaceID}, uuid.Nil, v.WorkspaceID.String()
	if v.CustomerID != nil {
		ent, cust, key = events.EntityRef{Type: EntityType, ID: *v.CustomerID}, *v.CustomerID, v.CustomerID.String()
	}
	if v.TeamID != nil {
		key += ":" + v.TeamID.String()
	}
	p := map[string]any{"scope": v.Scope, "customer_id": v.CustomerID, "team_id": v.TeamID, "mode": v.Mode, "filter_changed": v.FilterChanged, "hide_label_id": v.HideLabelID,
		"assignee_display": v.AssigneeDisplay, "affected_estimate": v.AffectedEstimate, "settings_changed": nonNilStrings(v.SettingsChanged)}
	e := internalEvent(evVisibility, ent, cust, key+":"+events.IKSync(0, 1), p)
	return withAudit(e, "security", "security", nil)
}
