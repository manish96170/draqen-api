package fieldcfg

import (
	"encoding/json"

	"github.com/google/uuid"
)

// Required modes, customer_editable values, edit modes and default kinds of data-model 3.11.
const (
	RequiredNever        = "never"
	RequiredOnCreate     = "on_create"
	RequiredOnTransition = "on_transition"
	RequiredAlways       = "always"
	CustomerNever        = "never"
	CustomerUntilTriaged = "until_triaged"
	CustomerAlways       = "always"
	EditAnyone           = "anyone"
	EditRestricted       = "restricted"
	DefaultNone          = "none"
	DefaultStatic        = "static"
	DefaultCurrentUser   = "current_user"
	DefaultTeamDefault   = "team_default"
	DefaultRoleDefault   = "role_default"
	KindBuiltin          = "builtin"
	KindCustom           = "custom"
)

// Scope names of a layer (source map values), indexed by Row.Level().
var scopeNames = [4]string{"workspace", "team", "type", "team+type"}

// EditableBy is the editable_by document used when edit_mode is restricted.
type EditableBy struct {
	RoleIDs  []uuid.UUID `json:"role_ids"`
	GroupIDs []uuid.UUID `json:"group_ids"`
}

// Resolved is one folded field: the element of effective_field_configs.fields.items (03 3.12). FieldDefault is the same shape (the base).
type Resolved struct {
	Field                    string            `json:"field"`
	Kind                     string            `json:"kind"`
	Key                      string            `json:"key"`
	Type                     string            `json:"type"`
	IsVisible                bool              `json:"is_visible"`
	RequiredMode             string            `json:"required_mode"`
	RequiredStatusIDs        []uuid.UUID       `json:"required_status_ids"`
	RequiredStatusCategories []string          `json:"required_status_categories"`
	CustomerVisible          bool              `json:"customer_visible"`
	CustomerEditable         string            `json:"customer_editable"`
	EditMode                 string            `json:"edit_mode"`
	EditableBy               *EditableBy       `json:"editable_by"`
	LabelI18n                map[string]string `json:"label_i18n"`
	HelpI18n                 map[string]string `json:"help_i18n"`
	DefaultKind              string            `json:"default_kind"`
	DefaultValue             json.RawMessage   `json:"default_value"`
	GroupKey                 *string           `json:"group_key"`
	SortKey                  *string           `json:"sort_key"`
	Placement                map[string]bool   `json:"placement"`
	Archived                 bool              `json:"archived"`
}

// FieldDefault is the code default a fold starts from (data-model 4.1).
type FieldDefault = Resolved

// Row is one field_configs row; a nil attribute inherits.
type Row struct {
	Field                    string            `json:"field"`
	Team                     *uuid.UUID        `json:"team,omitempty"`
	IssueType                *uuid.UUID        `json:"issue_type,omitempty"`
	IsVisible                *bool             `json:"is_visible,omitempty"`
	RequiredMode             *string           `json:"required_mode,omitempty"`
	RequiredStatusIDs        []uuid.UUID       `json:"required_status_ids,omitempty"`
	RequiredStatusCategories []string          `json:"required_status_categories,omitempty"`
	CustomerVisible          *bool             `json:"customer_visible,omitempty"`
	CustomerEditable         *string           `json:"customer_editable,omitempty"`
	EditMode                 *string           `json:"edit_mode,omitempty"`
	EditableBy               *EditableBy       `json:"editable_by,omitempty"`
	LabelI18n                map[string]string `json:"label_i18n,omitempty"`
	HelpI18n                 map[string]string `json:"help_i18n,omitempty"`
	DefaultKind              *string           `json:"default_kind,omitempty"`
	DefaultValue             json.RawMessage   `json:"default_value,omitempty"`
	GroupKey                 *string           `json:"group_key,omitempty"`
	SortKey                  *string           `json:"sort_key,omitempty"`
	Placement                map[string]bool   `json:"placement,omitempty"`
}

// Level is the layer: 0 workspace, 1 team, 2 type, 3 team+type (the generated column of field_configs).
func (r *Row) Level() int {
	l := 0
	if r.Team != nil {
		l++
	}
	if r.IssueType != nil {
		l += 2
	}
	return l
}

// Scope is the scope name recorded in the source map.
func (r *Row) Scope() string { return scopeNames[r.Level()] }

// SourceMap maps an attribute (unit anchor, or "label_i18n.<lang>", "help_i18n.<lang>", "placement.<key>") to the scope that set it.
type SourceMap map[string]string
