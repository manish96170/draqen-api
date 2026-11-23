package settings

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type Key string

type Def struct {
	Key          Key
	Category     string
	ValueType    string
	Schema       json.RawMessage
	Default      json.RawMessage
	Scopes       []string // workspace,team,role,user
	InheritGroup string
	Lockable     bool
	FeatureKey   string
	Sensitive    bool
	InstanceMax  json.RawMessage
	Owner        string
}

type Registry interface {
	Def(key Key) (*Def, bool)
	All() []*Def
}

type Context struct {
	TeamID, UserID uuid.UUID
	RoleIDs        []uuid.UUID
}

type Source struct {
	Scope string
	ID    uuid.UUID
}

type Inherited struct {
	From  Source
	Value json.RawMessage
}

type Resolved struct {
	Key       Key
	Value     json.RawMessage
	Source    Source
	Locked    bool
	LockedAt  *Source
	Inherited *Inherited
	Default   json.RawMessage
}

type Service interface {
	// Resolve follows the 03 4.3 algorithm; one cached map per (ws, settings_epoch).
	Resolve(ctx context.Context, q db.Querier, ws uuid.UUID, key Key, c Context) (Resolved, error)
	// Set validates schema/scope/lock/plan, bumps settings_epoch, emits setting.updated; the caller checks the atom (except user scope).
	Set(ctx context.Context, tx db.Tx, ws uuid.UUID, key Key, scope Source, value json.RawMessage, by uuid.UUID) error
	Reset(ctx context.Context, tx db.Tx, ws uuid.UUID, key Key, scope Source, by uuid.UUID) error
	Lock(ctx context.Context, tx db.Tx, ws uuid.UUID, key Key, scope Source, locked bool, by uuid.UUID) error
	DeleteScope(ctx context.Context, tx db.Tx, ws uuid.UUID, scopeType string, scopeID uuid.UUID) error
	ListScope(ctx context.Context, q db.Querier, ws uuid.UUID, scope Source) ([]Resolved, error)
}
