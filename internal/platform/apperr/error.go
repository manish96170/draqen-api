package apperr

import (
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/authz"
)

func (e *Error) Error() string {
	if e.Cause != nil {
		return string(e.Code) + ": " + e.Message + ": " + e.Cause.Error()
	}
	return string(e.Code) + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.Cause }

// New builds an error with the default status and English message of the code. params are key, value pairs for localisation.
// Unknown codes get 500.
func New(code Code, msgKey string, params ...any) *Error {
	info, ok := table[code]
	if !ok {
		info = codeInfo{http.StatusInternalServerError, "An unexpected error occurred."}
	}
	if msgKey == "" {
		msgKey = "error." + string(code)
	}
	e := &Error{Code: code, Status: info.status, MessageKey: msgKey, Message: info.message}
	for i := 0; i+1 < len(params); i += 2 {
		k, ok := params[i].(string)
		if !ok {
			continue
		}
		if e.Params == nil {
			e.Params = map[string]any{}
		}
		e.Params[k] = params[i+1]
	}
	return e
}

func (e *Error) ext(k string, v any) *Error {
	if e.Extensions == nil {
		e.Extensions = map[string]any{}
	}
	e.Extensions[k] = v
	return e
}

func Validation(fields ...FieldError) *Error {
	e := New(CodeValidationFailed, "")
	e.Fields = fields
	return e
}

func NotFound(entity string) *Error {
	e := New(CodeNotFound, entity+".error.not_found")
	e.Message = "The " + entity + " was not found."
	return e
}

// Forbidden is the generic 403 and never carries the decision reason.
func Forbidden(d authz.Decision) *Error { return New(CodeForbidden, "") }

// ForbiddenExplained adds extensions.why; call it only after the authz boundary verified the actor holds authz.explain.self.
func ForbiddenExplained(d authz.Decision) *Error {
	e := New(CodeForbidden, "")
	if d.Reason != "" {
		_ = e.ext("why", d.Reason)
	}
	return e
}

// Conflict carries current in extensions.current; nil gives the generic conflict without any object (D-07).
func Conflict(current any) *Error {
	e := New(CodeConflict, "")
	if current != nil {
		_ = e.ext("current", current)
	}
	return e
}

func EntitlementRequired(feature string) *Error {
	return New(CodeEntitlementRequired, "").ext("feature", feature)
}
