package fields

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Field kinds of FieldDef.kind.
const (
	KindBuiltin = "builtin"
	KindCustom  = "custom"
	KindRole    = "role"
)

// Def is one field definition as the API returns it (FieldDef of contract/fields.yaml). A built-in entry has no id.
type Def struct {
	ID               *uuid.UUID        `json:"id"`
	Field            string            `json:"field"`
	Kind             string            `json:"kind"`
	Key              string            `json:"key"`
	Type             string            `json:"type"`
	EntityType       string            `json:"entity_type"`
	NameI18n         map[string]string `json:"name_i18n"`
	DescriptionI18n  map[string]string `json:"description_i18n,omitempty"`
	IsRoleField      bool              `json:"is_role_field"`
	TypeConfig       json.RawMessage   `json:"type_config"`
	Options          []Option          `json:"options,omitempty"`
	IsIndexed        bool              `json:"is_indexed"`
	IndexSuggestedAt *time.Time        `json:"index_suggested_at"`
	SchemaVersion    int               `json:"schema_version"`
	Archived         bool              `json:"archived"`
	LockedByJobID    *uuid.UUID        `json:"locked_by_job_id"`
	SortKey          string            `json:"sort_key"`
	Version          int               `json:"version"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

// Option is one option of a select field. Archived options stay (old values still render) and cannot be newly chosen.
type Option struct {
	ID         uuid.UUID         `json:"id"`
	Key        string            `json:"key"`
	LabelI18n  map[string]string `json:"label_i18n"`
	Color      *string           `json:"color,omitempty"`
	SortKey    string            `json:"sort_key"`
	ArchivedAt *time.Time        `json:"archived_at,omitempty"`
}

// OptionInput is one entry of a replace-set (PUT options) or of the options of a new field. An entry with an id keeps that option; without
// one a live or archived option of the same key is kept, else a new option is made.
type OptionInput struct {
	ID        *uuid.UUID        `json:"id"`
	Key       string            `json:"key"`
	LabelI18n map[string]string `json:"label_i18n"`
	Color     *string           `json:"color"`
}

// CreateInput is the body of createField.
type CreateInput struct {
	Key             string
	Type            string
	EntityType      string
	NameI18n        map[string]string
	DescriptionI18n map[string]string
	IsRoleField     bool
	TypeConfig      json.RawMessage
	Options         []OptionInput
}

// PatchInput is the body of updateField. A nil map or raw message is absent; ClearDescription removes the description.
type PatchInput struct {
	ExpectedVersion  int
	NameI18n         map[string]string
	DescriptionI18n  map[string]string
	ClearDescription bool
	TypeConfig       json.RawMessage
	IsIndexed        *bool
	SortKey          *string
}

// ListQuery is the filter and position of listFields. After is the sealed cursor of the previous page.
type ListQuery struct {
	Kind            string
	EntityType      string
	IncludeArchived bool
	First           int
	After           string
}

// PageInfo is the forward page info of the contract.
type PageInfo struct {
	HasNextPage bool    `json:"has_next_page"`
	EndCursor   *string `json:"end_cursor"`
}

// Page is FieldPage.
type Page struct {
	Nodes    []Def    `json:"nodes"`
	PageInfo PageInfo `json:"page_info"`
}

// Reference is one row of config_references that targets the field.
type Reference struct {
	ReferrerType string    `json:"referrer_type"`
	ReferrerID   uuid.UUID `json:"referrer_id"`
	RefPath      string    `json:"ref_path"`
}

// Layer is one field_configs row of the field.
type Layer struct {
	Scope       string     `json:"scope"`
	TeamID      *uuid.UUID `json:"team_id"`
	IssueTypeID *uuid.UUID `json:"issue_type_id"`
}

// Count is issues_with_value: exact up to ExactCount, then Estimated.
type Count struct {
	Count     int  `json:"count"`
	Estimated bool `json:"estimated"`
}

// Usage is FieldUsage.
type Usage struct {
	IssuesWithValue     Count       `json:"issues_with_value"`
	References          []Reference `json:"references"`
	ReferencesTruncated bool        `json:"references_truncated"`
	Layers              []Layer     `json:"layers"`
}
