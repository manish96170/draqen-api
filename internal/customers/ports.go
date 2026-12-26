package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// API is the public interface of the customer aggregate (F14 2.2); other modules call only this. Every writer runs in its own tenant
// transaction of the actor's workspace and emits its customer.* events in it.
type API interface {
	Create(ctx context.Context, actor reqctx.Actor, in CreateInput) (View, error)
	Get(ctx context.Context, actor reqctx.Actor, q GetQuery) (View, error)
	List(ctx context.Context, actor reqctx.Actor, q ListQuery) (Page, error)
	Update(ctx context.Context, actor reqctx.Actor, in UpdateInput) (View, error)
}

var _ API = (*Service)(nil)

// GetQuery names a customer by uuid or slug.
type GetQuery struct{ Ref string }

// Store is the customers table access. Every call runs on the querier of a tenant transaction the caller opened; ws is named in every statement.
type Store interface {
	NoteStore
	ProjectStore
	TierStore
	LifeStore
	FXStore
	ReportStore
	DomainStore
	RequestStore
	VisibilityStore
	DefaultTier(ctx context.Context, q db.Querier, ws uuid.UUID) (*uuid.UUID, error)
	TierUsable(ctx context.Context, q db.Querier, ws, tier uuid.UUID) (bool, error)
	OwnerInternal(ctx context.Context, q db.Querier, ws, user uuid.UUID) (bool, error)
	// LockCreate takes the transaction advisory lock that serializes the creators of a workspace (limit, name and slug).
	LockCreate(ctx context.Context, q db.Querier, ws uuid.UUID) error
	CountCounted(ctx context.Context, q db.Querier, ws uuid.UUID) (int64, error)
	NameTaken(ctx context.Context, q db.Querier, ws uuid.UUID, name string, self uuid.UUID) (bool, error)
	SlugsTaken(ctx context.Context, q db.Querier, ws uuid.UUID, cands []string, self uuid.UUID) (map[string]bool, error)
	// Insert writes the row and returns it; inserted is false (no error) when a unique index refused it.
	Insert(ctx context.Context, q db.Querier, c Customer) (Customer, bool, error)
	// Get reads one customer (uuid or slug) through the visibility composer; a row the actor cannot see is NotFound, the same as a missing one.
	Get(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ref string) (Customer, error)
	// Lookup reads a live customer by uuid or slug of the workspace WITHOUT a lock and without a visibility check: the caller decides scope and permission.
	Lookup(ctx context.Context, q db.Querier, ws uuid.UUID, ref string) (Customer, error)
	// GetForUpdate locks and reads a live customer by uuid or slug of the workspace, merged-away ones included; no visibility check (the caller authorizes the row).
	GetForUpdate(ctx context.Context, q db.Querier, ws uuid.UUID, ref string) (Customer, error)
	Update(ctx context.Context, q db.Querier, c Customer) (Customer, error)
	List(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, in ListSpec) ([]Customer, []Cursor, error)
	// Count is the bounded total_count of the same filter (visibility, archived, filters; no cursor); capped is true past CountCap.
	Count(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, in ListSpec) (n int, capped bool, err error)
}

// ListSpec is a validated ListQuery with its order, cursor position and page size.
type ListSpec struct {
	Query ListQuery
	Order Order
	After *Cursor
	Limit int // rows to read: the page size plus one
}

// Order is one order_by and order_dir: the sort expression, its SQL type, the direction, whether the key is nullable (nulls always last) and
// whether the id tie-break runs descending (only the name sort, whose index is read backward).
type Order struct {
	Name, Expr, Cast string
	Desc, Nullable   bool
	IDDesc           bool
	Financial        bool // arr_base_cents: needs customer.financial.read (RULE-3)
}

// Cursor is the keyset position of the last row: its sort value as text (Null when the key is null) and its id.
type Cursor struct {
	Val  string
	Null bool
	ID   uuid.UUID
}
