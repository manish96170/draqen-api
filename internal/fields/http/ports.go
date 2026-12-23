package fieldshttp

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// ErrNotEnabled: the issue type is not enabled in the team (RULE-53, 422 not_enabled_in_team).
var ErrNotEnabled = errors.New("fieldshttp: issue type not enabled in team")

// ErrNotFound: the team, type or issue does not exist or is not visible to the caller.
var ErrNotFound = errors.New("fieldshttp: not found")

// Effective is *fieldcfg.Cache. It opens its own short transactions, so a handler calls it outside its own transaction.
type Effective interface {
	Effective(ctx context.Context, ws, team uuid.UUID, issueType *uuid.UUID) (*fieldcfg.Effective, error)
}

// Resolver is *fieldcfg.Service for the per-user step.
type Resolver interface {
	ForActor(ctx context.Context, e *fieldcfg.Effective, a fieldcfg.ActorView, issue *fieldcfg.IssueView) ([]fieldcfg.ResolvedField, error)
	DefaultsFor(ctx context.Context, q db.Querier, in fieldcfg.DefaultsInput, e *fieldcfg.Effective) (map[string]json.RawMessage, error)
}

// Matrix answers the field.<key>.view and field.<key>.edit atoms of one caller in one team with one call (authz.FieldMatrix). An error denies.
type Matrix interface {
	For(ctx context.Context, q db.Querier, actor reqctx.Actor, team uuid.UUID) (view, edit func(key string) bool, err error)
}

// Facts are the caller facts ForActor needs besides the matrix.
type Facts struct {
	Customer        bool
	RoleIDs, Groups []uuid.UUID
	Langs           []string
}

// Actors loads Facts from the caller's membership rows, in the caller's workspace.
type Actors interface {
	Facts(ctx context.Context, q db.Querier, actor reqctx.Actor) (Facts, error)
}

// Types resolves the type reference (id or key) of a team: ErrNotFound for an unknown or invisible team, ErrNotEnabled for a type without an
// enabled binding. A nil type with a nil error is the team-level context of a team without team_issue_types (RULE-53).
type Types interface {
	Resolve(ctx context.Context, q db.Querier, ws, team uuid.UUID, ref string) (*uuid.UUID, error)
}

// IssueRef is what the issue field-config needs about an issue the caller may see.
type IssueRef struct {
	TeamID, IssueTypeID uuid.UUID
	StatusCategory      string
}

// Issues reads one issue through the visibility predicate: an issue the caller cannot see is ErrNotFound.
type Issues interface {
	Ref(ctx context.Context, q db.Querier, actor reqctx.Actor, id uuid.UUID) (IssueRef, error)
}

// Option is one select option.
type Option struct {
	ID        uuid.UUID         `json:"id"`
	Key       string            `json:"key"`
	LabelI18n map[string]string `json:"label_i18n"`
	Color     *string           `json:"color"`
	SortKey   string            `json:"sort_key"`
}

// Options reads the non-archived options of custom fields of the workspace, by field id.
type Options interface {
	Options(ctx context.Context, q db.Querier, ws uuid.UUID, fields []uuid.UUID) (map[uuid.UUID][]Option, error)
}
