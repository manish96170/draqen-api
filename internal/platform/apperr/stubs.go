package apperr

import "github.com/manish96170/draqen-api/internal/platform/authz"

const stub = "apperr: not implemented (F00-U02)"

func (e *Error) Error() string { panic(stub) }

func (e *Error) Unwrap() error { panic(stub) }

func New(code Code, msgKey string, params ...any) *Error { panic(stub) }

func Validation(fields ...FieldError) *Error { panic(stub) }

// NotFound is also used for "not visible" (404, never 403).
func NotFound(entity string) *Error { panic(stub) }

// Forbidden includes extensions.why when the actor may see it.
func Forbidden(d authz.Decision) *Error { panic(stub) }

// Conflict is a 409 carrying the current object (expected_version mismatch).
func Conflict(current any) *Error { panic(stub) }

// Gate is a 422 gate_failed with extensions.gate = {rule_id, message, missing[]}.
func Gate(g GateInfo) *Error { panic(stub) }

// EntitlementRequired returns code entitlement_required with Status EntitlementStatusDefault (403) and extensions.feature. It never reads
// configuration; the wire status is chosen by Policy at render time (X5).
func EntitlementRequired(feature string) *Error { panic(stub) }

// Wrap maps pgx/sqlstate/context errors to codes (23505 conflict, 23503 validation_failed, 57014 503, 42501 internal + alarm).
func Wrap(err error) *Error { panic(stub) }

// Policy carries the injected per-instance rendering choices; the zero value is the default (entitlement_required stays 403). It holds no
// global state, so two instances with different settings render side by side. The router builds one from instance config
// api.entitlement_status (402 or 403) and passes it in router.Deps.
type Policy struct{ EntitlementStatus int }

// Render renders application/problem+json; only Render may rewrite the status of entitlement_required, from Policy.
func (p Policy) Render(e *Error, requestID string, lang string) (status int, body []byte) {
	panic(stub)
}

// Problem renders with the zero Policy (403 for entitlement_required).
func Problem(e *Error, requestID string, lang string) (status int, body []byte) { panic(stub) }
