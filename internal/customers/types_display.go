package customers

import (
	"encoding/json"

	"github.com/google/uuid"
)

// Setting keys of the display settings (F14 3.3, RULE-53). The first two exist at workspace scope only (D-sd-17).
const (
	KeyVisibilityMode = "customers.visibility_mode"
	KeyHideLabelID    = "customers.hide_label_id"
	KeyShowAssignee   = "service_desk.show_assignee_to_customers"
	KeyShowLabels     = "customers.show_labels"
	KeyShowComponents = "customers.show_components"
	KeyShowSLADue     = "customers.show_sla_due"
	KeyShowPriority   = "customers.show_priority"
	KeyShowIssueType  = "customers.show_issue_type"
)

// Scopes and sources of the display settings.
const (
	DisplayScopeWS    = "workspace"
	DisplayScopeTeam  = "team"
	SourceDefault     = "default"
	DisplaySourceTeam = "team"
	DisplaySourceWS   = "workspace"
)

// DisplayPatch is DisplaySettingsWrite: Values holds the raw JSON of each key (null clears the value at this scope, so the next scope applies).
type DisplayPatch struct {
	Scope  string
	TeamID *uuid.UUID
	Values map[string]json.RawMessage
}

// DisplayValue is one effective value and the scope it comes from.
type DisplayValue struct {
	Value  any    `json:"value"`
	Source string `json:"source"`
}

// DisplayView is DisplaySettings: the effective values at the scope with their source.
type DisplayView struct {
	Scope  string                  `json:"scope"`
	TeamID *uuid.UUID              `json:"team_id"`
	Values map[string]DisplayValue `json:"values"`
}

// DisplayChange is the audit and event input of a display write: the explicit values at the written scope before and after (nil = not set there).
type DisplayChange struct {
	Scope         string
	TeamID        *uuid.UUID
	Before, After map[string]any
	Changed       []string
}
