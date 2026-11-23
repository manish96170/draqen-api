package apperr

import "net/http"

type codeInfo struct {
	status  int
	message string
}

// Cross-cutting codes of 12-api-conventions.md section 6 beyond the frozen constants; the code set stays open.
const (
	CodeKeyMintingDisabled Code = "key_minting_disabled"
	CodeAccountBanned      Code = "account_banned"
)

var table = map[Code]codeInfo{
	CodeUnauthenticated:      {http.StatusUnauthorized, "Authentication is required."},
	CodeForbidden:            {http.StatusForbidden, "You are not allowed to do this."},
	CodeNotFound:             {http.StatusNotFound, "The resource was not found."},
	CodeValidationFailed:     {http.StatusBadRequest, "The request is invalid."},
	CodeConflict:             {http.StatusConflict, "The request conflicts with the current state."},
	CodeGateFailed:           {http.StatusUnprocessableEntity, "A workflow gate failed."},
	CodeRateLimited:          {http.StatusTooManyRequests, "Too many requests."},
	CodeCostExceeded:         {http.StatusTooManyRequests, "The request cost exceeds the per-request cap."},
	CodeEntitlementRequired:  {EntitlementStatusDefault, "Your plan does not include this feature."},
	CodeInternal:             {http.StatusInternalServerError, "An unexpected error occurred."},
	CodeSettingLocked:        {http.StatusConflict, "The setting is locked."},
	CodeSyncExpired:          {http.StatusGone, "The sync position expired; bootstrap again."},
	CodeRequestInProgress:    {http.StatusConflict, "The request is still in progress."},
	CodeIdempotencyKeyReuse:  {http.StatusConflict, "The idempotency key was used with a different request."},
	CodeReplayUnavailable:    {http.StatusConflict, "The original response is not available for replay."},
	CodeSettingDisabled:      {http.StatusForbidden, "The setting is disabled."},
	CodeServiceUnavailable:   {http.StatusServiceUnavailable, "The service is temporarily unavailable."},
	CodeEscalationForbidden:  {http.StatusForbidden, "The grant would escalate privileges."},
	CodeKeyAudienceMismatch:  {http.StatusForbidden, "The credential audience does not match this endpoint."},
	CodeRegistrationDisabled: {http.StatusNotFound, "Registration is disabled."},
	CodeKeyMintingDisabled:   {http.StatusForbidden, "Creating or rotating credentials is disabled for this workspace."},
	CodeAccountBanned:        {http.StatusForbidden, "This account is banned."},
}

// AllCodes lists every known code in a stable order (tests, i18n parity checks).
func AllCodes() []Code {
	return []Code{
		CodeUnauthenticated, CodeForbidden, CodeNotFound, CodeValidationFailed, CodeConflict, CodeGateFailed,
		CodeRateLimited, CodeCostExceeded, CodeEntitlementRequired, CodeInternal, CodeSettingLocked, CodeSyncExpired,
		CodeRequestInProgress, CodeIdempotencyKeyReuse, CodeReplayUnavailable, CodeSettingDisabled,
		CodeServiceUnavailable, CodeEscalationForbidden, CodeKeyAudienceMismatch, CodeRegistrationDisabled,
		CodeKeyMintingDisabled, CodeAccountBanned,
	}
}
