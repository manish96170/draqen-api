package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// TiersAPI is the tier part of the customer interface; handlers (F14-U-05 http, not wired) call only this.
type TiersAPI interface {
	ListTiers(ctx context.Context, actor reqctx.Actor, includeArchived bool) (TierList, error)
	CreateTier(ctx context.Context, actor reqctx.Actor, in TierInput) (TierView, error)
	UpdateTier(ctx context.Context, actor reqctx.Actor, in TierInput) (TierView, error)
	ArchiveTier(ctx context.Context, actor reqctx.Actor, in ArchiveTierInput) error
}

// LifeAPI is archive, restore and delete of a customer, plus the guard later units call before they add a contact or a request.
type LifeAPI interface {
	Archive(ctx context.Context, actor reqctx.Actor, in LifeInput) (View, error)
	Restore(ctx context.Context, actor reqctx.Actor, in LifeInput) (View, error)
	Delete(ctx context.Context, actor reqctx.Actor, in DeleteInput) error
	RequireAcceptsNew(ctx context.Context, q db.Querier, ws, customer uuid.UUID) error
}

// ReportsAPI is the read side: groups, summary and the activity feed.
type ReportsAPI interface {
	Groups(ctx context.Context, actor reqctx.Actor, q GroupQuery) (GroupList, error)
	Summary(ctx context.Context, actor reqctx.Actor, ref string) (Summary, error)
	Activity(ctx context.Context, actor reqctx.Actor, q ActivityQuery) (ActivityPage, error)
}

var (
	_ TiersAPI   = (*Service)(nil)
	_ LifeAPI    = (*Service)(nil)
	_ ReportsAPI = (*Service)(nil)
)

// LifeOp is what Life writes: the archive, the restore or the soft delete of a locked customer.
type LifeOp string

const (
	LifeArchive LifeOp = "archive"
	LifeRestore LifeOp = "restore"
	LifeDelete  LifeOp = "delete"
)

// TierStore is the customer_tiers table access. Every call runs on the querier of a tenant transaction; ws is named in every statement. The writers
// run under LockTiers (one tier writer per workspace); a customer write that names a tier takes the tier row FOR SHARE (TierUsable, DefaultTier).
type TierStore interface {
	LockTiers(ctx context.Context, q db.Querier, ws uuid.UUID) error
	TiersList(ctx context.Context, q db.Querier, ws uuid.UUID, archived bool) ([]TierRow, error)
	// TierCounts counts, per tier, the customers the actor may read that point at it (not deleted; archived and merged-away ones included).
	TierCounts(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor) (map[uuid.UUID]int, error)
	// TierByRef reads a tier by uuid or key; lock takes FOR UPDATE. TierNotFound when absent.
	TierByRef(ctx context.Context, q db.Querier, ws uuid.UUID, ref string, lock bool) (TierRow, error)
	TierDefault(ctx context.Context, q db.Querier, ws uuid.UUID) (*TierRow, error)
	// TierLastKey is the greatest sort key of the live tiers ("" when none).
	TierLastKey(ctx context.Context, q db.Querier, ws uuid.UUID) (string, error)
	// TierGap reads the sort key of the live tier before and the greatest sort key below it among the other live tiers (self left out); ok is false
	// when before is not a live tier.
	TierGap(ctx context.Context, q db.Querier, ws, before, self uuid.UUID) (lo, hi string, ok bool, err error)
	// TierClearDefault unsets the live default tier other than keep and returns it (nil when there was none).
	TierClearDefault(ctx context.Context, q db.Querier, ws, keep uuid.UUID) (*TierRow, error)
	PolicyUsable(ctx context.Context, q db.Querier, ws, id uuid.UUID) (bool, error)
	CalendarUsable(ctx context.Context, q db.Querier, ws, id uuid.UUID) (bool, error)
	TierInsert(ctx context.Context, q db.Querier, t TierRow) (TierRow, error)
	// TierSave writes the editable columns of the locked row and bumps the version.
	TierSave(ctx context.Context, q db.Querier, t TierRow) (TierRow, error)
	TierArchive(ctx context.Context, q db.Querier, t TierRow) (TierRow, error)
	TierCustomerCount(ctx context.Context, q db.Querier, ws, tier uuid.UUID) (int, error)
	// TierMoveBatch moves up to limit live customers (ascending id) from one tier to another, bumping their versions, and returns them as they are now.
	TierMoveBatch(ctx context.Context, q db.Querier, ws, from, to uuid.UUID, limit int) ([]Customer, error)
	// TierMoveDeleted moves the soft-deleted customers too (a restore must not land on an archived tier) and returns how many.
	TierMoveDeleted(ctx context.Context, q db.Querier, ws, from, to uuid.UUID) (int, error)
}

// LifeStore is archive, restore, delete and the guard of the customer row.
type LifeStore interface {
	// Life writes op on the locked row at its version and returns the new row.
	Life(ctx context.Context, q db.Querier, c Customer, op LifeOp) (Customer, error)
	ActiveMembers(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (bool, error)
	// LockShare reads a live customer FOR SHARE (NotFound when absent or deleted): archive and delete take FOR UPDATE, so the two serialize.
	LockShare(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (Customer, error)
}

// DomainStore reads the sender domains the CustomerSnap of an event carries.
type DomainStore interface {
	// DomainsOf returns the domains (text, ascending) of the customers, one grouped read; a customer without any is absent from the map.
	DomainsOf(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID][]string, error)
}

// ReportStore is groups, summary and the activity feed.
type ReportStore interface {
	Groups(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, in GroupQuery) ([]Group, error)
	// Summary: requests says the actor holds customer_request.read on this customer; without it open_requests and linked_issue_count are not computed (nil).
	Summary(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws, customer uuid.UUID, requests bool) (Summary, error)
	// ActivityPos reads the created_at of an event of the customer (CursorStale when it is gone).
	ActivityPos(ctx context.Context, q db.Querier, ws, customer, id uuid.UUID) (ActivityPos, error)
	ActivityPage(ctx context.Context, q db.Querier, ws, customer uuid.UUID, after *ActivityPos, limit int) ([]ActivityRow, error)
}
