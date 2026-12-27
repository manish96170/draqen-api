// kb:authoring

package category

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// API is the public interface of the category service (F13 2.2); other modules call only this. Every method runs in its own tenant
// transaction of the actor's workspace and emits the kb_category.* events in it.
type API interface {
	Create(ctx context.Context, actor reqctx.Actor, in CreateInput) (kb.Category, error)
	Update(ctx context.Context, actor reqctx.Actor, in UpdateInput) (kb.Category, error)
	Move(ctx context.Context, actor reqctx.Actor, in MoveInput) (kb.Category, error)
	Delete(ctx context.Context, actor reqctx.Actor, in DeleteInput) error
	SetScopes(ctx context.Context, actor reqctx.Actor, in ScopesInput) (Scoped, error)
	List(ctx context.Context, actor reqctx.Actor, q ListQuery) ([]kb.Category, error)
}

var _ API = (*Service)(nil)

// Store is the category table access. Every call runs on the querier of a tenant transaction the caller opened; ws is named in every statement.
type Store interface {
	DefaultLanguage(ctx context.Context, q db.Querier, ws uuid.UUID) (string, error)
	// Peek reads the language of a live category without a lock; LockPaths then takes the transaction advisory lock of (workspace, language)
	// that serialises every path writer, and GetForUpdate locks the row. This order avoids a lock cycle between the two.
	Peek(ctx context.Context, q db.Querier, ws, id uuid.UUID) (string, error)
	LockPaths(ctx context.Context, q db.Querier, ws uuid.UUID, language string) error
	// PeekAudience reads the audience of a live category without a lock (the Update decides on it whether to take the workspace guard).
	PeekAudience(ctx context.Context, q db.Querier, ws, id uuid.UUID) (kb.Audience, error)
	GetForUpdate(ctx context.Context, q db.Querier, ws, id uuid.UUID) (kb.Category, error)
	// PathsAmong returns which of the exact candidate paths are live for another category than self.
	PathsAmong(ctx context.Context, q db.Querier, ws uuid.UUID, language string, cands []string, self uuid.UUID) (map[string]bool, error)
	// ArticleSlugTaken reports a live article of the category (same language) with that slug (RULE-14: the URL of an article and a child category).
	ArticleSlugTaken(ctx context.Context, q db.Querier, ws uuid.UUID, language string, category uuid.UUID, slug string) (bool, error)
	// WiderArticles counts live published articles of the category whose audience is one of audiences (RULE-4).
	WiderArticles(ctx context.Context, q db.Querier, ws, id uuid.UUID, audiences []string) (int, error)
	// BumpVersion raises kb_categories.version by one and returns it (a scope change).
	BumpVersion(ctx context.Context, q db.Querier, ws, id uuid.UUID) (int, error)
	DropRedirects(ctx context.Context, q db.Querier, ws uuid.UUID, language string, paths []string) error
	DropTargetRedirects(ctx context.Context, q db.Querier, ws, id uuid.UUID) error
	Tier(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (*uuid.UUID, error)
	// Ancestors returns the category and its ancestors, root first.
	Ancestors(ctx context.Context, q db.Querier, ws, id uuid.UUID) ([]ChainNode, error)
	// LockSet locks the ancestors of ids and the subtree of root (uuid.Nil for none) in one root-to-leaf statement (the chain lock order).
	LockSet(ctx context.Context, q db.Querier, ws, root uuid.UUID, ids ...uuid.UUID) error
	// SubtreeNodes lists the live descendants ids and their ancestors below root, hidden ones included, shallowest first.
	SubtreeNodes(ctx context.Context, q db.Querier, ws, root uuid.UUID, ids []uuid.UUID) ([]SubNode, error)
	// CountLive counts the live categories of the language (RULE-16); the caller holds the path lock of the language.
	CountLive(ctx context.Context, q db.Querier, ws uuid.UUID, language string) (int, error)
	Descendants(ctx context.Context, q db.Querier, ws uuid.UUID, language, path string) ([]kb.Category, error)
	Siblings(ctx context.Context, q db.Querier, ws uuid.UUID, language string, parent *uuid.UUID, except uuid.UUID) ([]Sibling, error)
	// Insert writes c; inserted is false (no error) when a unique index refused the row (ON CONFLICT DO NOTHING keeps the transaction alive).
	Insert(ctx context.Context, q db.Querier, c kb.Category) (out kb.Category, inserted bool, err error)
	Update(ctx context.Context, q db.Querier, c kb.Category) (kb.Category, error)
	Rewrite(ctx context.Context, q db.Querier, ws uuid.UUID, changes []Change) (map[uuid.UUID]int, error)
	Redirect(ctx context.Context, q db.Querier, ws uuid.UUID, language string, paths []string, ids []uuid.UUID, live []string) error
	Empty(ctx context.Context, q db.Querier, ws, id uuid.UUID) (children, articles bool, err error)
	SoftDelete(ctx context.Context, q db.Querier, ws, id uuid.UUID, at time.Time) (int, error)
	List(ctx context.Context, q db.Querier, ws uuid.UUID, v visibility.Viewer, in ListQuery) ([]kb.Category, error)
}
