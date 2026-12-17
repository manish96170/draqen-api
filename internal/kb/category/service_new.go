// kb:authoring

package category

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Service is the category authoring service. Create, Update, Move and Delete each run in one transaction: path lock, row lock, path and
// depth planning, writes, redirects and events commit together.
type Service struct {
	db    db.DB
	authz authz.Authorizer
	store Store
	newID func() uuid.UUID
}

// New builds the service; newID makes category ids (ids.New in production, a counter in tests).
func New(d db.DB, a authz.Authorizer, s Store, newID func() uuid.UUID) (*Service, error) {
	if d == nil || a == nil || s == nil || newID == nil {
		return nil, ErrBadDeps
	}
	return &Service{db: d, authz: a, store: s, newID: newID}, nil
}

func wsOf(actor reqctx.Actor) (uuid.UUID, error) {
	if actor.WorkspaceID == uuid.Nil {
		return uuid.Nil, ErrNoWorkspace
	}
	return actor.WorkspaceID, nil
}

// write authorizes the actor for kb.category.manage and runs fn in a tenant transaction of its workspace.
func (s *Service) write(ctx context.Context, actor reqctx.Actor, fn func(ctx context.Context, tx db.Tx, ws uuid.UUID) error) error {
	if err := s.authz.Require(ctx, actor, AtomManage, authz.Scope{}, false); err != nil {
		return err
	}
	ws, err := wsOf(actor)
	if err != nil {
		return err
	}
	return s.db.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error { return fn(ctx, tx, ws) })
}

// lock takes the path lock of the category's (workspace, language) and then the row lock; the order is the same in every writer.
func (s *Service) lock(ctx context.Context, tx db.Tx, ws, id uuid.UUID) (kb.Category, error) {
	lang, err := s.store.Peek(ctx, tx, ws, id)
	if err != nil {
		return kb.Category{}, err
	}
	if err = s.store.LockPaths(ctx, tx, ws, lang); err != nil {
		return kb.Category{}, err
	}
	return s.store.GetForUpdate(ctx, tx, ws, id)
}

func checkVersion(c kb.Category, expected int) error {
	if expected > 0 && expected != c.Version {
		return kb.VersionConflict(c)
	}
	return nil
}

// place sets slug, path and depth of c under the parent path (empty for a root) at parentDepth: the reserved-word and depth rules, then the
// first free path (B78-KBPATH1: -2, -3 ... on the last segment). The caller holds the path lock; the unique index stays the safety net.
func (s *Service) place(ctx context.Context, tx db.Tx, c *kb.Category, parentPath string, parentDepth int, slug string) error {
	depth := parentDepth + 1
	if depth > kb.MaxCategoryDepth {
		return kb.CategoryDepth()
	}
	if kb.IsReservedCategorySlug(slug, depth) {
		return kb.SlugReserved("slug", slug)
	}
	base := JoinPath(parentPath, slug)
	seen, err := s.store.PathsLike(ctx, tx, c.WorkspaceID, c.Language, base)
	if err != nil {
		return err
	}
	free, ok := kb.NextFreePath(base, func(p string) bool { return seen[p] && p != c.Path }, 0)
	if !ok {
		return kb.SlugTaken(slug)
	}
	c.Slug, c.Path, c.Depth = LastSegment(free), free, depth
	return nil
}

func slugTaken(err error, slug string) error {
	if e := apperr.Wrap(err); e != nil && e.Code == apperr.CodeConflict {
		return kb.SlugTaken(slug)
	}
	return err
}
