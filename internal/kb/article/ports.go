// kb:authoring

package article

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// API is the public interface of the article service (F13 2.2); other modules call only this. Every writer runs in its own tenant
// transaction of the actor's workspace and emits its kb_article.* events in it.
type API interface {
	Create(ctx context.Context, actor reqctx.Actor, in CreateInput) (Article, error)
	Update(ctx context.Context, actor reqctx.Actor, in UpdateInput) (Article, error)
	Delete(ctx context.Context, actor reqctx.Actor, in DeleteInput) error
	Restore(ctx context.Context, actor reqctx.Actor, in RestoreInput) (Article, error)
	Get(ctx context.Context, actor reqctx.Actor, q GetQuery) (Article, error)
	List(ctx context.Context, actor reqctx.Actor, q ListQuery) (Page, error)
	SubmitReview(ctx context.Context, actor reqctx.Actor, in SubmitReviewInput) (Article, error)
	Review(ctx context.Context, actor reqctx.Actor, in ReviewInput) (Article, error)
	Publish(ctx context.Context, actor reqctx.Actor, in PublishInput) (Article, error)
	CancelSchedule(ctx context.Context, actor reqctx.Actor, in CancelScheduleInput) (Article, error)
	Unpublish(ctx context.Context, actor reqctx.Actor, in TransitionInput) (Article, error)
	Archive(ctx context.Context, actor reqctx.Actor, in TransitionInput) (Article, error)
	MarkReviewed(ctx context.Context, actor reqctx.Actor, in TransitionInput) (Article, error)
	SetScopes(ctx context.Context, actor reqctx.Actor, in ScopesInput) (Article, error)
	ListVersions(ctx context.Context, actor reqctx.Actor, q VersionsQuery) (VersionPage, error)
	GetVersion(ctx context.Context, actor reqctx.Actor, q VersionQuery) (Version, error)
	DiffVersions(ctx context.Context, actor reqctx.Actor, q DiffQuery) (DiffResult, error)
	RestoreVersion(ctx context.Context, actor reqctx.Actor, in RestoreVersionInput) (Article, error)
}

var _ API = (*Service)(nil)

// Store is the article table access. Every call runs on the querier of a tenant transaction the caller opened; ws is named in every statement.
type Store interface {
	PublishStore
	JobStore
	ScopeStore
	VersionStore
	DefaultLanguage(ctx context.Context, q db.Querier, ws uuid.UUID) (string, error)
	Tier(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (*uuid.UUID, error)
	// PeekArticle reads the category and language of an article, deleted ones included, without a lock (the lock set is built from it).
	PeekArticle(ctx context.Context, q db.Querier, ws, id uuid.UUID) (Peek, error)
	// LockPaths takes the transaction advisory lock of (workspace, language) that the category writers of KB-05 take first (the same key),
	// so an article slug and a child category slug never race (RULE-14).
	LockPaths(ctx context.Context, q db.Querier, ws uuid.UUID, language string) error
	// LockChain share-locks the given categories and their ancestors root to leaf (depth, id) in ONE statement: the lock order the category
	// writers of KB-05 expect from an article transaction, taken BEFORE the article row.
	LockChain(ctx context.Context, q db.Querier, ws uuid.UUID, ids ...uuid.UUID) error
	// Chain returns the category and its ancestors, root first; empty when the category does not exist.
	Chain(ctx context.Context, q db.Querier, ws, id uuid.UUID) ([]ChainNode, error)
	// SlugsTaken returns which of the candidate slugs a live article of the language, or a live category with the same parent (RULE-14), holds.
	SlugsTaken(ctx context.Context, q db.Querier, ws uuid.UUID, language string, category *uuid.UUID, self uuid.UUID, cands []string) (map[string]bool, error)
	GroupState(ctx context.Context, q db.Querier, ws, group uuid.UUID, language string) (exists, taken bool, err error)
	InsertGroup(ctx context.Context, q db.Querier, ws, id uuid.UUID, language string) error
	// GetForUpdate locks and reads the article (deleted ones too) with its working draft.
	GetForUpdate(ctx context.Context, q db.Querier, ws, id uuid.UUID) (Article, error)
	// InsertHead writes the head; inserted is false (no error) when a unique index refused the row.
	InsertHead(ctx context.Context, q db.Querier, a Article, createdBy string) (bool, error)
	// InsertVersion writes a draft version row; its version_no is the next one of the article. The caller points draft_version_id at it.
	InsertVersion(ctx context.Context, q db.Querier, d Draft) error
	SetDraft(ctx context.Context, q db.Querier, ws, article, version uuid.UUID) error
	UpdateHead(ctx context.Context, q db.Querier, a Article) (int, error)
	UpdateDraft(ctx context.Context, q db.Querier, d Draft, resetReview bool) error
	SoftDelete(ctx context.Context, q db.Querier, ws, id uuid.UUID, at time.Time) (int, error)
	Undelete(ctx context.Context, q db.Querier, ws, id uuid.UUID, slug string) (int, error)
	DropRedirects(ctx context.Context, q db.Querier, ws uuid.UUID, language string, paths []string) error
	Redirect(ctx context.Context, q db.Querier, ws uuid.UUID, language, oldPath string, article uuid.UUID) error
	// Get reads one article: through the audience predicate, or (draftView, an author) any live article.
	Get(ctx context.Context, q db.Querier, ws uuid.UUID, v visibility.Viewer, draftView bool, id uuid.UUID) (Article, error)
	Siblings(ctx context.Context, q db.Querier, ws uuid.UUID, v visibility.Viewer, group uuid.UUID) ([]TranslationRef, error)
	List(ctx context.Context, q db.Querier, ws uuid.UUID, v visibility.Viewer, author bool, in ListSpec) ([]Summary, []string, error)
}

// ListSpec is a validated ListQuery with its order, cursor position and page size.
type ListSpec struct {
	Query ListQuery
	Order Order
	After *Cursor
	Limit int // rows to read: the page size plus one
	Now   time.Time
}

// Order is one order_by value: the sort expression, its SQL type, and whether it runs descending.
type Order struct {
	Name, Expr, Cast string
	Desc, Nullable   bool
}

// Cursor is the keyset position of the last row: its sort value as text and its id.
type Cursor struct {
	Sort string
	ID   uuid.UUID
}
