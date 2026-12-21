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

// write runs fn in a tenant transaction of the actor (installed in ctx, so events and audit carry the authenticated actor, not a system
// actor). kb.category.manage is checked inside the transaction, where the authorizer reads its epochs.
func (s *Service) write(ctx context.Context, actor reqctx.Actor, fn func(ctx context.Context, tx db.Tx, ws uuid.UUID) error) error {
	ws, err := wsOf(actor)
	if err != nil {
		return err
	}
	ctx = reqctx.WithActor(ctx, actor)
	return guardError(s.db.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		if err := s.authz.Require(ctx, actor, AtomManage, authz.Scope{}, false); err != nil {
			return err
		}
		return fn(ctx, tx, ws)
	}))
}

// lock takes the workspace guard lock first when guarded (the write can change audience, parent or deletion: RULE-4 triggers), then the path lock of the category's (workspace, language), then locks the affected set root to leaf in ONE statement (the ancestors
// of the category and of the target parent, and the subtree of the category), then reads the row. Article publishers lock their category
// chain root to leaf as well (see checkNarrowing), so the two never wait for each other in opposite order.
func (s *Service) lock(ctx context.Context, tx db.Tx, ws, id uuid.UUID, guarded bool, target *uuid.UUID) (kb.Category, error) {
	if guarded {
		if err := kb.LockGuard(ctx, tx, ws); err != nil {
			return kb.Category{}, err
		}
	}
	lang, err := s.store.Peek(ctx, tx, ws, id)
	if err != nil {
		return kb.Category{}, err
	}
	if err = s.store.LockPaths(ctx, tx, ws, lang); err != nil {
		return kb.Category{}, err
	}
	ids := []uuid.UUID{id}
	if target != nil {
		ids = append(ids, *target)
	}
	if err = s.store.LockSet(ctx, tx, ws, id, ids...); err != nil {
		return kb.Category{}, err
	}
	return s.store.GetForUpdate(ctx, tx, ws, id)
}

func checkVersion(c kb.Category, expected int) error {
	switch {
	case expected < 0:
		return fieldErr("expected_version", "invalid", "Must not be negative.")
	case expected > 0 && expected != c.Version:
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
	seen, err := s.store.PathsAmong(ctx, tx, c.WorkspaceID, c.Language, candidates(base), c.ID)
	if err != nil {
		return err
	}
	free, ok := kb.NextFreePathCap(base, func(p string) bool { return seen[p] }, MaxSuffix, MaxExplicitSlugLen)
	if !ok {
		return kb.SlugTaken(slug)
	}
	last := LastSegment(free)
	if err = s.articleFree(ctx, tx, *c, slug, last); err != nil {
		return err
	}
	c.Slug, c.Path, c.Depth = last, free, depth
	return nil
}

// candidates are the exact paths NextFreePath can ask about (the suffix shortens a long last segment), so the lookup sees every one.
func candidates(base string) []string { return PathCandidates(base) }

// PathCandidates are the candidate paths of a base within the category cap.
func PathCandidates(base string) []string {
	out := []string{base}
	for n := 2; n <= MaxSuffix+1; n++ {
		if p, ok := kb.WithPathSuffixCap(base, n, MaxExplicitSlugLen); ok {
			out = append(out, p)
		}
	}
	return out
}

// articleFree is RULE-14: a child category may not share its slug with a live article of the parent category (one URL, two targets).
func (s *Service) articleFree(ctx context.Context, tx db.Tx, c kb.Category, wanted, last string) error {
	if c.ParentID == nil {
		return nil
	}
	for _, sl := range []string{wanted, last} {
		taken, err := s.store.ArticleSlugTaken(ctx, tx, c.WorkspaceID, c.Language, *c.ParentID, sl)
		if err != nil {
			return err
		}
		if taken {
			return kb.SlugTaken(sl)
		}
	}
	return nil
}

func slugTaken(err error, slug string) error {
	if e := apperr.Wrap(err); e != nil && e.Code == apperr.CodeConflict {
		return kb.SlugTaken(slug)
	}
	return err
}

// NextFreeCategoryPath is the free path of a base under the category cap (60 characters on the last segment); taken answers for a full path.
func NextFreeCategoryPath(base string, taken func(string) bool) (string, bool) {
	return kb.NextFreePathCap(base, taken, MaxSuffix, MaxExplicitSlugLen)
}
