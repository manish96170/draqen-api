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

// EntitlementRequired returns code entitlement_required with Status EntitlementStatusDefault (403) and extensions.feature; Problem is the only
// place that may rewrite the status, from the injected instance config api.entitlement_status (402 or 403); no global mutable setting (X5).
func EntitlementRequired(feature string) *Error { panic(stub) }

// Wrap maps pgx/sqlstate/context errors to codes (23505 conflict, 23503 validation_failed, 57014 503, 42501 internal + alarm).
func Wrap(err error) *Error { panic(stub) }

// Problem renders application/problem+json.
func Problem(e *Error, requestID string, lang string) (status int, body []byte) { panic(stub) }
