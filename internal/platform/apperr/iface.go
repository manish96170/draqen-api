package apperr

import (
	"time"

	"github.com/google/uuid"
)

type Code string

// Constants carry the prefix Code because the doc's bare names (Forbidden, NotFound, Conflict, EntitlementRequired) clash with the constructors.
const (
	CodeUnauthenticated      Code = "unauthenticated"
	CodeForbidden            Code = "forbidden"
	CodeNotFound             Code = "not_found"
	CodeValidationFailed     Code = "validation_failed"
	CodeConflict             Code = "conflict"
	CodeGateFailed           Code = "gate_failed"
	CodeRateLimited          Code = "ratelimited"
	CodeCostExceeded         Code = "cost_exceeded"
	CodeEntitlementRequired  Code = "entitlement_required"
	CodeInternal             Code = "internal"
	CodeSettingLocked        Code = "setting_locked"
	CodeSyncExpired          Code = "sync_expired"
	CodeRequestInProgress    Code = "request_in_progress"
	CodeIdempotencyKeyReuse  Code = "idempotency_key_reuse"
	CodeReplayUnavailable    Code = "replay_unavailable"
	CodeSettingDisabled      Code = "setting_disabled"
	CodeServiceUnavailable   Code = "service_unavailable"
	CodeEscalationForbidden  Code = "escalation_forbidden"  // 403 (D-02, batch 15)
	CodeKeyAudienceMismatch  Code = "key_audience_mismatch" // 403 (F28 RULE-28, D-04)
	CodeRegistrationDisabled Code = "registration_disabled" // 404 (F28, D-16)
)

// EntitlementStatusDefault is the status of entitlement_required: 403 until conventions X5 (402 per F19, 402 or 403 per F00) is resolved.
const EntitlementStatusDefault = 403

type FieldError struct{ Path, Message, Code, MessageKey string }

type Missing struct{ Field, Reason string }

type GateInfo struct {
	RuleID  uuid.UUID
	Message string
	Missing []Missing
}

type Error struct {
	Code       Code
	Status     int    // default per code table (F00 2.2), overridable
	MessageKey string // i18n key, e.g. "issue.error.not_found"
	Message    string // English fallback
	Params     map[string]any
	Fields     []FieldError
	Extensions map[string]any // gate, feature, why, current, retry_after_s ...
	Retry      time.Duration  // sets Retry-After
	Cause      error          // never serialised

	// fixedStatus keeps Status when Policy.Render would substitute the configured entitlement status. Unexported on purpose: the public
	// Extensions map never decides rendering; only EntitlementBlocked sets it.
	fixedStatus bool
}
