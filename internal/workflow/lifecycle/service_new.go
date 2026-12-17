package lifecycle

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Deps are the collaborators; every one is mandatory.
type Deps struct {
	Authz        authz.Authorizer
	Store        Store
	Live         Live
	Drafts       Drafts
	Config       Config // optional: nil until the config engine with the workflow domain is wired (Discard and Validate then fail closed)
	Registry     Registry
	Emit         Emitter
	Entitlements Entitlements
}

// Service is the workflow lifecycle. Its exported methods authorize themselves.
type Service struct{ d Deps }

func New(d Deps) (*Service, error) {
	if d.Authz == nil || d.Store == nil || d.Live == nil || d.Drafts == nil || d.Registry == nil || d.Emit == nil || d.Entitlements == nil {
		return nil, ErrBadDeps
	}
	return &Service{d}, nil
}

func wsOf(ctx context.Context, actor reqctx.Actor) (uuid.UUID, error) {
	if ti, ok := db.TxInfoFrom(ctx); ok && ti.Workspace != uuid.Nil {
		return ti.Workspace, nil
	}
	if actor.WorkspaceID != uuid.Nil {
		return actor.WorkspaceID, nil
	}
	return uuid.Nil, ErrNoWorkspace
}
