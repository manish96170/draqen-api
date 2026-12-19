// kb:authoring

package article

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// maxAttempts bounds the retries of a write whose lock set was built from a stale peek.
const maxAttempts = 3

// Service is the article service. A writer runs in one transaction: path lock, category chain share lock, article row lock, writes,
// redirects and events commit together.
type Service struct {
	db    db.DB
	authz authz.Authorizer
	store Store
	newID func() uuid.UUID
	ring  *cursorkey.Ring
}

// New builds the service; newID makes ids (ids.New in production, a counter in tests); ring seals the list cursors (nil: List fails closed).
func New(d db.DB, a authz.Authorizer, s Store, newID func() uuid.UUID, ring *cursorkey.Ring) (*Service, error) {
	if d == nil || a == nil || s == nil || newID == nil {
		return nil, ErrBadDeps
	}
	return &Service{db: d, authz: a, store: s, newID: newID, ring: ring}, nil
}

func wsOf(actor reqctx.Actor) (uuid.UUID, error) {
	if actor.WorkspaceID == uuid.Nil {
		return uuid.Nil, ErrNoWorkspace
	}
	return actor.WorkspaceID, nil
}

// write runs fn in a tenant transaction of the actor (installed in ctx, so events carry the authenticated actor, not a system actor). fn
// returns errRetry when the row it locked is not the one its lock set was built for; the transaction rolls back and fn runs again.
func (s *Service) write(ctx context.Context, actor reqctx.Actor, fn func(ctx context.Context, tx db.Tx, ws uuid.UUID) error) error {
	ws, err := wsOf(actor)
	if err != nil {
		return err
	}
	ctx = reqctx.WithActor(ctx, actor)
	for try := 0; try < maxAttempts; try++ {
		err = s.db.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error { return fn(ctx, tx, ws) })
		if !errors.Is(err, errRetry) {
			return err
		}
	}
	return ErrBusy
}

// holds reports whether the actor holds at least one of the atoms on the resource scope.
func (s *Service) holds(ctx context.Context, actor reqctx.Actor, sc authz.Scope, atoms ...string) (bool, error) {
	for _, a := range atoms {
		d, err := s.authz.Can(ctx, actor, a, sc)
		if err != nil {
			return false, err
		}
		if d.Allow {
			return true, nil
		}
	}
	return false, nil
}

// requireAny is the 403 of the contract when the actor holds none of the atoms.
func (s *Service) requireAny(ctx context.Context, actor reqctx.Actor, sc authz.Scope, atoms ...string) error {
	ok, err := s.holds(ctx, actor, sc, atoms...)
	if err != nil || ok {
		return err
	}
	return apperr.Forbidden(authz.Decision{})
}

// scopeOf is the resource of an article for kb.author's own_only condition: the actor counts as its creator when it created or owns it.
func scopeOf(actor reqctx.Actor, a Article) authz.Scope {
	creator := uuid.Nil
	if a.CreatedByID != nil {
		creator = *a.CreatedByID
	}
	if a.OwnerID != nil && *a.OwnerID == actor.UserID {
		creator = actor.UserID
	}
	return authz.Scope{Attrs: authz.Attrs{CreatorID: creator}}
}
