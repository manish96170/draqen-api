package lifecycle

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// Row is the workflows row.
type Row struct {
	ID               uuid.UUID
	NameI18n         map[string]string
	NameDefault      string
	DescriptionI18n  map[string]string
	SeedKey          *string
	Version          int
	PublishedVersion int
	CreatedAt        time.Time
	UpdatedAt        time.Time
	ArchivedAt       *time.Time
}

// Usage counts what depends on the workflow.
type Usage struct {
	Teams      int `json:"teams"`
	IssueTypes int `json:"issue_types"`
	Issues     int `json:"issues"`
}

// Draft is the open draft of a workflow as stored.
type Draft struct {
	ID          uuid.UUID
	Version     int
	BaseVersion int
	Status      string
	Document    json.RawMessage
	Validation  json.RawMessage
	UpdatedByID uuid.UUID
	UpdatedAt   time.Time
}

// View is one workflow with its usage; Live and Draft are set when asked for. The live document carries no SLA pause list: the SLA port of
// module 05 is not wired (publish.UnavailableSLA), so the list is unknown, not empty.
type View struct {
	Row
	Usage Usage
	Live  *draft.Doc
	Draft *Draft
}

// GateType is one gate_types row; Available is false when the workspace plan lacks the entitlement the type needs.
type GateType struct {
	Key                 string
	SchemaVersion       int
	ParamsSchema        json.RawMessage
	RequiresEntitlement *string
	ApplicableOn        []string
	Available           bool
}
