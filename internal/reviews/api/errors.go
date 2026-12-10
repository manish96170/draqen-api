package reviewsapi

import "net/http"

// Problem codes owned by the reviews feature (F29 section 4.1). The cross-cutting codes (unauthenticated, forbidden,
// not_found, validation_failed, conflict, gate_failed, ratelimited, cost_exceeded, entitlement_required) belong to apperr.
// Problem.code is an open string; these are the review-specific values clients may meet.
const (
	CodeReviewModeDisabled    = "review_mode_disabled"
	CodeCodeAccessDisabled    = "code_access_disabled"
	CodeAccountNotLinked      = "account_not_linked"
	CodeAccountNeedsReauth    = "account_needs_reauth"
	CodeProviderForbidden     = "provider_forbidden"
	CodeProviderUnavailable   = "provider_unavailable"
	CodeProviderRateLimited   = "provider_rate_limited"
	CodeDiffTooLarge          = "diff_too_large"
	CodeUnsupportedByProvider = "unsupported_by_provider"
	CodeMergeBlocked          = "merge_blocked"
	CodeHeadMoved             = "head_moved"
)

// ProblemStatus maps every review-specific code to its HTTP status.
var ProblemStatus = map[string]int{
	CodeReviewModeDisabled:    http.StatusForbidden,
	CodeCodeAccessDisabled:    http.StatusForbidden,
	CodeAccountNotLinked:      http.StatusConflict,
	CodeAccountNeedsReauth:    http.StatusConflict,
	CodeProviderForbidden:     http.StatusForbidden,
	CodeProviderUnavailable:   http.StatusBadGateway,
	CodeProviderRateLimited:   http.StatusTooManyRequests,
	CodeDiffTooLarge:          http.StatusRequestEntityTooLarge,
	CodeUnsupportedByProvider: http.StatusUnprocessableEntity,
	CodeMergeBlocked:          http.StatusConflict,
	CodeHeadMoved:             http.StatusConflict,
}

// Reasons carried in details.reason of a 409 conflict.
const (
	ReasonHeadMoved     = "head_moved"
	ReasonNotMergeable  = "not_mergeable"
	ReasonAlreadyMerged = "already_merged"
	ReasonStaleSnooze   = "stale_snooze"
)

// Blockers listed in details.blockers of merge_blocked (MergeInfo.blockers uses the same values).
var MergeBlockers = []string{
	"checks_failed", "checks_pending", "changes_requested", "not_approved", "conflicts", "behind",
	"draft", "queue_required", "provider_rule", "no_provider_rights", "already_merged",
}
