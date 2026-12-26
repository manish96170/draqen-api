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

	settings  Settings
	ents      Entitlements
	urls      URLBuilder
	reviewers Reviewers
}

// New builds the service; deps are required (no permissive defaults: the plan, the review setting and the reviewer check fail closed when missing); newID makes ids (ids.New in production, a counter in tests); ring seals the list cursors (nil: List fails closed).
func New(d db.DB, a authz.Authorizer, s Store, newID func() uuid.UUID, ring *cursorkey.Ring, deps PublishDeps) (*Service, error) {
	if d == nil || a == nil || s == nil || newID == nil || !deps.complete() {
		return nil, ErrBadDeps
	}
	return &Service{db: d, authz: a, store: s, newID: newID, ring: ring, settings: deps.Settings, ents: deps.Entitlements, urls: deps.URLs, reviewers: deps.Reviewers}, nil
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
			return guardError(err)
		}
	}
	return ErrBusy
}

// Each authorization check names its atoms as constants (authzlint atom-const). kb.author is own_only: the engine needs the creator of the
// resource, so every check passes a scope (selfScope for a create and for the list, scopeOf for an article that exists).

// selfScope is the resource of an article the actor would create: the actor is its creator.
func selfScope(actor reqctx.Actor) authz.Scope {
	return authz.Scope{Attrs: authz.Attrs{CreatorID: actor.UserID}}
}

// canAuthoring is an internal author's check on a resource: kb.author (own_only), kb.review or kb.publish.
func (s *Service) canAuthoring(ctx context.Context, actor reqctx.Actor, sc authz.Scope) (bool, error) {
	for _, f := range []func() (authz.Decision, error){
		func() (authz.Decision, error) { return s.authz.Can(ctx, actor, AtomAuthor, sc) },
		func() (authz.Decision, error) { return s.authz.Can(ctx, actor, AtomReview, authz.Scope{}) },
		func() (authz.Decision, error) { return s.authz.Can(ctx, actor, AtomPublish, authz.Scope{}) },
	} {
		if d, err := f(); err != nil || d.Allow {
			return d.Allow, err
		}
	}
	return false, nil
}

// canDraft is the draft view of getKbArticle: kb.author on this article (own_only) or kb.review. kb.publish alone is not enough.
func (s *Service) canDraft(ctx context.Context, actor reqctx.Actor, sc authz.Scope) (bool, error) {
	if d, err := s.authz.Can(ctx, actor, AtomAuthor, sc); err != nil || d.Allow {
		return d.Allow, err
	}
	d, err := s.authz.Can(ctx, actor, AtomReview, authz.Scope{})
	return d.Allow, err
}

// mayGet is THE check of "may this actor get an article", used by getKbArticle and by the body of a 409 so the two can never differ: canGet
// with the scope of a read, which is the actor as creator (kb.read.internal, which kb.author implies, lets an author read any article; own_only
// restricts editing and the draft view, not reading).
func (s *Service) mayGet(ctx context.Context, actor reqctx.Actor) (bool, error) {
	return s.canGet(ctx, actor, selfScope(actor))
}

// canGet is the permission of getKbArticle, exactly the x-permissions of the contract (mode any): kb.read, kb.read.internal, kb.author (own_only
// on this article) or kb.review. kb.publish alone is NOT enough. Get and the body of a 409 use this one function.
func (s *Service) canGet(ctx context.Context, actor reqctx.Actor, sc authz.Scope) (bool, error) {
	for _, f := range []func() (authz.Decision, error){
		func() (authz.Decision, error) { return s.authz.Can(ctx, actor, AtomRead, authz.Scope{}) },
		func() (authz.Decision, error) { return s.authz.Can(ctx, actor, AtomReadInternal, authz.Scope{}) },
		func() (authz.Decision, error) { return s.authz.Can(ctx, actor, AtomAuthor, sc) },
		func() (authz.Decision, error) { return s.authz.Can(ctx, actor, AtomReview, authz.Scope{}) },
	} {
		if d, err := f(); err != nil || d.Allow {
			return d.Allow, err
		}
	}
	return false, nil
}

// canList is the permission of listKbArticles, exactly its x-permissions (mode any): kb.author, kb.review or kb.publish. kb.read alone is
// not enough (readers use search and home).
func (s *Service) canList(ctx context.Context, actor reqctx.Actor) (bool, error) {
	return s.canAuthoring(ctx, actor, selfScope(actor))
}

func forbidden() error { return apperr.Forbidden(authz.Decision{}) }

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
