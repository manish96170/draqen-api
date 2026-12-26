package customers

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// RequestsAPI is the request part of the customer interface; handlers (F14-U-09 http, not wired) call only this.
type RequestsAPI interface {
	CreateRequest(ctx context.Context, actor reqctx.Actor, in RequestCreate) (Request, error)
	GetRequest(ctx context.Context, actor reqctx.Actor, id uuid.UUID) (Request, error)
	ListRequests(ctx context.Context, actor reqctx.Actor, q RequestListQuery) (RequestPage, error)
	UpdateRequest(ctx context.Context, actor reqctx.Actor, in RequestUpdate) (Request, error)
	DeleteRequest(ctx context.Context, actor reqctx.Actor, id uuid.UUID) error
	GetIssueDemand(ctx context.Context, actor reqctx.Actor, ref string) (IssueDemand, error)
	RestoreRequest(ctx context.Context, actor reqctx.Actor, id uuid.UUID) (Request, error)
	LinkRequest(ctx context.Context, actor reqctx.Actor, id uuid.UUID, issueRef string) (LinkResult, error)
	UnlinkRequest(ctx context.Context, actor reqctx.Actor, id uuid.UUID, issueRef string) (LinkResult, error)
	TopRequested(ctx context.Context, actor reqctx.Actor, q TopQuery) (TopRequested, error)
}

var _ RequestsAPI = (*Service)(nil)

// IssueAccess is the narrow transactional port to the issue rows (lane A/B provides the production adapter; this module has none, so a missing provider
// DENIES: link and unlink fail closed with the 404 of an invisible issue). Both calls run on the writer's transaction.
type IssueAccess interface {
	// Visible reads, without a lock, the live issue named by ref (uuid or identifier) when the actor may read it (central issue.read predicate).
	Visible(ctx context.Context, tx db.Tx, actor reqctx.Actor, ref string) (IssueInfo, bool, error)
	// LockVisible takes the issue row FOR SHARE and answers like Visible on the locked row.
	LockVisible(ctx context.Context, tx db.Tx, actor reqctx.Actor, id uuid.UUID) (IssueInfo, bool, error)
}

// DemandPublisher publishes the sync change packets of the demand columns without bumping issues.version. issues.port.PublishDenormalised does not exist
// on main: fake only (lane B item). The module emits no per-issue demand event.
type DemandPublisher interface {
	PublishDemand(ctx context.Context, tx db.Tx, ws uuid.UUID, issueIDs []uuid.UUID) error
}

// MergeMoveEnqueuer queues the idempotent MoveRequestLinks job for a merge or move event (fake only; the atomic enqueue adapter is lane A, as for the counters).
type MergeMoveEnqueuer interface {
	Enqueue(ctx context.Context, ws uuid.UUID, t DemandTouch, trigger string) error
}

// RequestStore is the customer_requests, customer_request_issues and issue_support access of the demand. Every call runs on the querier of a tenant
// transaction; ws is named in every statement.
type RequestStore interface {
	RequestGet(ctx context.Context, q db.Querier, ws, id uuid.UUID) (RequestRow, error)
	// RequestLock locks the requests FOR UPDATE in ascending id order, deleted ones included; absent ids are simply not returned.
	RequestLock(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) ([]RequestRow, error)
	RequestInsert(ctx context.Context, q db.Querier, r RequestRow) (RequestRow, error)
	// RequestSave writes the patchable columns and bumps version.
	RequestSave(ctx context.Context, q db.Querier, r RequestRow) (RequestRow, error)
	// RequestSetDeleted soft-deletes or restores (bumps version).
	RequestSetDeleted(ctx context.Context, q db.Querier, ws, id uuid.UUID, deleted bool) (RequestRow, error)
	// CustomerKeyShare locks the live customer row FOR KEY SHARE (the row the link insert references) BEFORE the issue, request and support locks. An ARCHIVED customer
	// is still linkable (RULE-4 refuses new requests, F14 does not forbid linking an existing one); a deleted or merged-away customer is the 404 of a missing request.
	CustomerKeyShare(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (bool, error)
	// ContactLock locks the customer's contact FOR KEY SHARE; false when it does not exist (or was deleted while this call waited).
	ContactLock(ctx context.Context, q db.Querier, ws, customer, contact uuid.UUID) (bool, error)
	RequestsPage(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws uuid.UUID, f RequestFilter, limit int) ([]RequestRow, error)
	LinkedIssues(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID][]LinkedIssue, error)

	LinkIssueIDs(ctx context.Context, q db.Querier, ws, request uuid.UUID) ([]uuid.UUID, error)
	LinkRequestIDs(ctx context.Context, q db.Querier, ws, issue uuid.UUID) ([]uuid.UUID, error)
	LinkInsert2(ctx context.Context, q db.Querier, ws, request, issue, customer, by uuid.UUID) (bool, error)
	LinkRemove(ctx context.Context, q db.Querier, ws, request, issue uuid.UUID) (bool, error)
	RequestLinkCount(ctx context.Context, q db.Querier, ws, request uuid.UUID) (int, error)
	IssueRequestCount(ctx context.Context, q db.Querier, ws, issue uuid.UUID) (int, error)
	// MoveLinks moves the links of source to target, dropping the (request, target) pairs that exist; it returns how many links moved.
	MoveLinks(ctx context.Context, q db.Querier, ws, source, target uuid.UUID) (int, error)
	DropDeletedIssueLinks(ctx context.Context, q db.Querier, ws, request uuid.UUID) ([]uuid.UUID, error)

	// LockIssues takes the existing issue rows FOR SHARE in ascending id order (step 0c of the lock order) and returns the ids it saw.
	LockIssues(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
	EnsureSupport(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) error
	LockSupport(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
	Rollup(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
	DemandOf(ctx context.Context, q db.Querier, ws, issue uuid.UUID) (DemandRow, error)
	// DistinctCustomers counts the distinct customers behind the live linked requests of the issues (customers_considered of the reconcile event).
	DistinctCustomers(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (int, error)
	MissingCurrencies(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) ([]string, error)
	// IssueVisibleRead resolves an issue (uuid or identifier) the actor may read through the central issue.read predicate; fail closed without the L1b provider.
	IssueVisibleRead(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws uuid.UUID, ref string) (uuid.UUID, bool, error)
	// DemandCustomers lists the distinct customers of the live linked requests of an issue with their request count, tier key and ARR base.
	DemandCustomers(ctx context.Context, q db.Querier, ws, issue uuid.UUID) ([]DemandCustomerRow, error)
	// MergedInto reads merged_into_issue_id of an issue (uuid.Nil when it is not merged away or the role cannot read it).
	MergedInto(ctx context.Context, q db.Querier, ws, issue uuid.UUID) (uuid.UUID, error)
	TopRequested(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws uuid.UUID, in TopQuery, limit int) ([]TopRow, error)
}

// RequestFilter is a validated request list filter.
type RequestFilter struct {
	Customer   uuid.UUID
	State, Src string
	Q          string
	IssueID    uuid.UUID
	Unlinked   bool
	AfterAt    *RequestPos
}

// RequestPos is the keyset position after which a page continues.
type RequestPos struct {
	ID uuid.UUID
	At time.Time
}
