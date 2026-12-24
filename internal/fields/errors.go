package fields

import (
	"errors"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// ErrBadDeps: a constructor was given a nil required port.
var ErrBadDeps = errors.New("fields: missing required dependency")

// ErrNoWorkspace: neither the transaction nor the actor names a workspace.
var ErrNoWorkspace = errors.New("fields: no workspace in the context")

// ErrNotFound is returned by a Store for a missing row; the service renders the generic not_found.
var ErrNotFound = errors.New("fields: not found")

// ErrNoCursorKey: the deployment has no server cursor key, a list cannot be signed (503, fail closed).
var ErrNoCursorKey = errors.New("fields: no cursor key")

// CodeLocked is the documented 409 of RULE-45 and RULE-46: a convert or backfill job holds the field.
const CodeLocked = apperr.Code("field_locked")

// invalid is the 422 of a semantic validation failure at one path (400 stays for a malformed body, which the router renders).
func invalid(path, code, msg string) *apperr.Error {
	e := apperr.Validation(apperr.FieldError{Path: path, Code: code, Message: msg})
	e.Status = http.StatusUnprocessableEntity
	return e
}

func locked() *apperr.Error {
	e := apperr.New(CodeLocked, "errors.field_locked.message")
	e.Status = http.StatusConflict
	e.Message = "A convert or backfill job holds this field."
	return e
}

func conflictWith(d Def) *apperr.Error { return apperr.Conflict(d) }

func apperrNotFound() *apperr.Error { return apperr.NotFound("field") }

func notFound() error { return apperrNotFound() }
