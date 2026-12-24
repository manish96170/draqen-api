package fields

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Atoms and limits of the field definition operations (contract/fields.yaml, F06 4.1).
const (
	AtomRead     = "field.definition.read"
	AtomManage   = "field.definition.manage"
	AtomRole     = "role_field.manage"
	AtomUsage    = "field.usage.read"
	LimitKey     = "custom_fields.max"
	MaxPerWS     = 200
	MaxOptions   = 200
	maxOptionAll = 1000
)

// Deps are the collaborators of Service. Authz, Store, Bump, Emit and Limits are mandatory; New rejects a nil one (no service path without
// the authorizer). Cursors may be nil: lists then answer 503.
type Deps struct {
	Authz   authz.Authorizer
	Store   Store
	Bump    Bumper
	Emit    Emitter
	Limits  Limits
	Cursors Sealer
}

// Service is the field definition service. Its methods authorize themselves, after their domain reads and before their writes.
type Service struct{ d Deps }

// New builds the service.
func New(d Deps) (*Service, error) {
	if d.Authz == nil || d.Store == nil || d.Bump == nil || d.Emit == nil || d.Limits == nil {
		return nil, ErrBadDeps
	}
	return &Service{d: d}, nil
}

func wsOf(ctx context.Context, a reqctx.Actor) (uuid.UUID, error) {
	if ti, ok := db.TxInfoFrom(ctx); ok && ti.Workspace != uuid.Nil {
		return ti.Workspace, nil
	}
	if a.WorkspaceID != uuid.Nil {
		return a.WorkspaceID, nil
	}
	return uuid.Nil, ErrNoWorkspace
}

func newID() uuid.UUID { return ids.New() }

func orNotFound(err error) error {
	if errors.Is(err, ErrNotFound) {
		return notFound()
	}
	return err
}
