package fieldcfg

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// CustomDef is a custom_field_defs row as far as the resolver needs it.
type CustomDef struct {
	ID       uuid.UUID // custom_field_defs.id: persisted values and the F04 PATCH custom object are keyed by it
	Key      string
	Type     string
	Archived bool
}

// Loader reads the inputs of a fold. The pgx implementation, the effective cache and the recompute job are F06-11; nothing here reads the database.
// Rows returns the field_configs rows of the workspace whose team is NULL or the given team and whose issue type is NULL or the given type (the
// query of F06 8.6); Service.Effective drops any other row. Defs returns the custom field definitions of the workspace, archived included.
type Loader interface {
	Rows(ctx context.Context, q db.Querier, ws, team uuid.UUID, issueType *uuid.UUID) ([]Row, error)
	Defs(ctx context.Context, q db.Querier, ws uuid.UUID) ([]CustomDef, error)
}

// Effective is the folded configuration of one (team, issue type): the content of an effective_field_configs row. Items are ordered by group
// rank then sort_key then field. ETag changes only when Items change (RULE-52); Sources is the per-field source map.
type Effective struct {
	TeamID      uuid.UUID
	IssueTypeID *uuid.UUID
	Items       []Resolved
	Defs        []CustomDef // the definitions the fold used (id to key)
	Sources     map[string]SourceMap
	ETag        string
	Epoch       int64 // config_epochs.fields_epoch the content was folded under; set by the cache, 0 for an uncached fold
}

// Item returns the resolved field by reference.
func (e *Effective) Item(field string) (Resolved, bool) {
	for i := range e.Items {
		if e.Items[i].Field == field {
			return e.Items[i], true
		}
	}
	return Resolved{}, false
}

// ActorView is what ForActor needs about the caller. CanView and CanEdit are the field atoms field.<key>.view and field.<key>.edit
// (authz.FieldMatrix, one call upstream); Customer is a customer or guest member type.
type ActorView struct {
	UserID          uuid.UUID
	Customer        bool
	Langs           []string // language chain, first match wins
	RoleIDs         []uuid.UUID
	GroupIDs        []uuid.UUID
	CanView         func(key string) bool
	CanEdit         func(key string) bool
	IncludeArchived bool
}

// IssueView is the issue state ForActor needs; nil on create.
type IssueView struct{ StatusCategory string }

// ResolvedField is one field of the per-user view (F06 4.3 ResolvedField).
type ResolvedField struct {
	Resolved
	Label, Help          string
	Visible, Editable    bool
	RequiredOnCreate     bool
	RequiredAlways       bool
	RequiredOnTransition TransitionTargets
}

// TransitionTargets are the statuses and categories whose entry requires the field.
type TransitionTargets struct {
	StatusIDs  []uuid.UUID `json:"status_ids"`
	Categories []string    `json:"status_categories"`
}

// RequirementInput is one write for Missing. Before is optional: with it an update reports an always field only when the write cleared it; without
// it (the gates.Change adapter has none) an update reports every empty always field (stricter reading, OPEN).
type RequirementInput struct {
	Workspace, TeamID uuid.UUID
	IssueTypeID       *uuid.UUID
	Create            bool
	StatusChanged     bool
	StatusID          uuid.UUID
	StatusCategory    string
	Before, After     any
	Changed           []string // explicit payload field keys; with Before, nil on an update means strict
}

// DefaultsInput is one create for Defaults.
type DefaultsInput struct {
	Workspace, TeamID uuid.UUID
	IssueTypeID       *uuid.UUID
	UserID            uuid.UUID
}

// Resolver is the contract of F06 2.2; Service is the implementation.
type Resolver interface {
	Effective(ctx context.Context, q db.Querier, ws, team uuid.UUID, issueType *uuid.UUID) (*Effective, error)
	ForActor(ctx context.Context, e *Effective, a ActorView, issue *IssueView) ([]ResolvedField, error)
	Missing(ctx context.Context, q db.Querier, in RequirementInput) ([]gates.Missing, error)
	Defaults(ctx context.Context, q db.Querier, in DefaultsInput) (map[string]json.RawMessage, error)
}

// ValueReader reads one field of the proposed state (gates.Change.After); its shape belongs to the issue write path (F04).
type ValueReader interface {
	Value(state any, field string) (raw json.RawMessage, present bool, err error)
}

// StatusCategories resolves the category of a status (the workflow engine owns the data).
type StatusCategories interface {
	Category(ctx context.Context, q db.Querier, ws, status uuid.UUID) (string, error)
}

// DefaultSource supplies the values of team_default and role_default kinds (role defaults are F06-15, later tier); nil omits those fields.
type DefaultSource interface {
	Value(ctx context.Context, q db.Querier, in DefaultsInput, field, kind string) (raw json.RawMessage, ok bool, err error)
}
