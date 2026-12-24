package customers

import (
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

var (
	// ErrDemandRetryLater: issues stayed locked through the retry passes; every other page is committed. The queue's bounded retries apply (QD-12 is lane A).
	ErrDemandRetryLater = errors.New("customers: demand_reconcile: rows are locked, retry later")
	// ErrBadDemand: a demand job without a workspace or with an unreadable payload, or a consumer without its ports.
	ErrBadDemand = errors.New("customers: bad demand job")
	// ErrLinksChanged: the link set of a request grew between the pre-read and the locks; the writer retries in a fresh transaction.
	ErrLinksChanged = errors.New("customers: the links of the request changed, retry")
)

// ErrIssueNotLockable: a linked or target issue has no issue_support row the transaction can lock (the issue is hidden from this role by row security and has no
// side row yet). Nothing was mutated. LANE A: the privileged read of QD-14/B96 must make such issues lockable.
var ErrIssueNotLockable = errors.New("customers: an issue cannot be locked by this role, retry later")

const (
	CodeRequestLinkLimit = "link_limit"
	KeyRequestLinkLimit  = "customers.error.link_limit"
	KeyRequestNotFound   = "customers.error.request_not_found"
)

// RequestNotFound is the 404 of a request that is absent, deleted or not readable: the same error for all three.
func RequestNotFound() *apperr.Error {
	e := apperr.NotFound("request")
	e.MessageKey = KeyRequestNotFound
	return e
}

// IssueNotFound is the 404 of an issue that is absent, deleted or not visible to the actor: the same error for all three.
func IssueNotFound() *apperr.Error { return apperr.NotFound("issue") }

// RequestLinkLimit is the 422 of a request at 50 issues or an issue at 2000 requests.
func RequestLinkLimit(path string) *apperr.Error {
	return unprocessable(path, CodeRequestLinkLimit, KeyRequestLinkLimit, "A request links at most 50 issues, an issue at most 2000 requests.")
}

// ScopeTooComplex is the 422 of a list whose read plan (customer-scoped grants, deny groups, intersections) could not fill a page within MaxListScan raw rows: the
// list refuses a plan it cannot page safely instead of returning a short page, a stranded cursor or a cursor that would name an unreadable row.
func ScopeTooComplex() *apperr.Error {
	return unprocessable("customer_id", "scope_too_complex", "customers.error.scope_too_complex", "The read scope is too complex to list; filter by customer_id.")
}
