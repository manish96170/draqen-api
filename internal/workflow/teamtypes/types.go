package teamtypes

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

// Row is one team_issue_types row.
type Row struct {
	IssueTypeID       uuid.UUID
	WorkflowID        uuid.UUID
	Enabled           bool
	Position          int
	DefaultTemplateID *uuid.UUID
	SLAPolicyID       *uuid.UUID
	Version           int
}

// Team is the team row fields the screen needs.
type Team struct {
	DefaultWorkflowID *uuid.UUID
	Version           int
}

// Item is one element of TeamIssueTypes.items. issue_count is omitted: a count must be composed with the caller's issue visibility (OPEN).
type Item struct {
	IssueTypeID       uuid.UUID  `json:"issue_type_id"`
	WorkflowID        uuid.UUID  `json:"workflow_id"`
	Enabled           bool       `json:"enabled"`
	Position          int        `json:"position"`
	DefaultTemplateID *uuid.UUID `json:"default_template_id"`
	SLAPolicyID       *uuid.UUID `json:"sla_policy_id"`
}

// View is TeamIssueTypes.
type View struct {
	TeamID            uuid.UUID  `json:"team_id"`
	DefaultWorkflowID *uuid.UUID `json:"default_workflow_id"`
	TransitionMode    string     `json:"transition_mode"`
	Version           int        `json:"version"`
	Items             []Item     `json:"items"`
}

// ItemInput is one element of TeamIssueTypesInput.items.
type ItemInput struct {
	IssueTypeID       uuid.UUID     `json:"issue_type_id"`
	WorkflowID        uuid.UUID     `json:"workflow_id"`
	Enabled           bool          `json:"enabled"`
	Position          int           `json:"position"`
	DefaultTemplateID *uuid.UUID    `json:"default_template_id"`
	SLAPolicyID       *uuid.UUID    `json:"sla_policy_id"`
	StatusMapping     []rebind.Pair `json:"status_mapping"`
}

// Input is TeamIssueTypesInput: a replace-set. Existing rows that are not listed are disabled (rows are never deleted).
type Input struct {
	ExpectedVersion   int
	DefaultWorkflowID *uuid.UUID
	Items             []ItemInput
}

// Result is the answer of Put: the new View, or the job that rebinds one issue type (202).
type Result struct {
	View  View
	JobID uuid.UUID
}

// HiddenFor is one status_visibility subject of StatusVisibility.hidden_for.
type HiddenFor struct {
	SubjectType string     `json:"subject_type"`
	RoleID      *uuid.UUID `json:"role_id,omitempty"`
	GroupID     *uuid.UUID `json:"group_id,omitempty"`
	MemberType  string     `json:"member_type,omitempty"`
}
