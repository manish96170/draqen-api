package customers

import (
	"errors"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

var (
	ErrBadDeps     = errors.New("customers: missing required dependency")
	ErrNoWorkspace = errors.New("customers: the actor has no workspace")
	ErrNoCursorKey = errors.New("customers: cursor key not configured")
)

// Problem codes (fields[].code or extensions.code) and their message keys.
const (
	CodeNameTaken         = "customer_name_taken"
	CodeSlugTaken         = "customer_slug_taken"
	CodeOwnerNotInternal  = "owner_not_internal"
	CodeTierUnavailable   = "tier_unavailable"
	CodeARRCurrencyPair   = "arr_currency_pair"
	CodeFinancialEdit     = "financial_edit_required"
	CodeFinancialRead     = "financial_read_required"
	CodeArchived          = "customer_archived"
	CodeMerged            = "customer_merged"
	CodeCursorInvalid     = "cursor_invalid"
	CodeCursorStale       = "cursor_stale"
	KeyNameTaken          = "customers.error.name_taken"
	KeyVersionConflict    = "customers.error.version_conflict"
	KeyNotFound           = "customers.error.not_found"
	KeyOwnerNotInternal   = "customers.error.owner_not_internal"
	KeyFinancialForbidden = "customers.error.financial_forbidden"
)

func unprocessable(path, code, key, msg string) *apperr.Error {
	e := apperr.Validation(apperr.FieldError{Path: path, Code: code, Message: msg, MessageKey: key})
	e.Status = http.StatusUnprocessableEntity
	if key != "" {
		e.MessageKey = key
	}
	return e
}

func fieldErr(path, code, msg string) *apperr.Error { return unprocessable(path, code, "", msg) }

// NotFound is the 404 of a customer that is absent, deleted or in another workspace.
func NotFound() *apperr.Error {
	e := apperr.NotFound("customer")
	e.MessageKey = KeyNotFound
	return e
}

func conflictCode(code, key string) *apperr.Error {
	e := apperr.New(apperr.CodeConflict, key)
	e.Extensions = map[string]any{"code": code}
	return e
}

// NameTaken is the 409 of RULE-1.
func NameTaken() *apperr.Error { return conflictCode(CodeNameTaken, KeyNameTaken) }

// SlugTaken is the 409 of an explicit slug that a live customer holds.
func SlugTaken() *apperr.Error { return conflictCode(CodeSlugTaken, "customers.error.slug_taken") }

// Archived is the 409 of a status change on an archived customer (RULE-4).
func Archived() *apperr.Error { return conflictCode(CodeArchived, "customers.error.archived") }

// Merged is the 409 of an edit of a customer that was merged away (RULE-8).
func Merged() *apperr.Error { return conflictCode(CodeMerged, "customers.error.merged") }

// VersionConflict is the 409 of a stale expected_version; current is the stripped or full view, nil when the actor may not read it (RULE-7).
func VersionConflict(current any) *apperr.Error {
	e := apperr.Conflict(current)
	e.MessageKey = KeyVersionConflict
	return e
}

// FinancialEditRequired is the 403 of RULE-3: the fields the actor may not write.
func FinancialEditRequired(paths ...string) *apperr.Error {
	e := apperr.New(apperr.CodeForbidden, KeyFinancialForbidden)
	for _, p := range paths {
		e.Fields = append(e.Fields, apperr.FieldError{Path: p, Code: CodeFinancialEdit, MessageKey: KeyFinancialForbidden, Message: "Needs customer.financial.edit."})
	}
	return e
}

// FinancialReadRequired is the 403 of RULE-3: a financial order or filter without customer.financial.read.
func FinancialReadRequired(path string) *apperr.Error {
	e := apperr.New(apperr.CodeForbidden, KeyFinancialForbidden)
	e.Fields = []apperr.FieldError{{Path: path, Code: CodeFinancialRead, MessageKey: KeyFinancialForbidden, Message: "Needs customer.financial.read."}}
	return e
}

// CursorStale is the 422 of a cursor whose last row no longer exists or is no longer visible to the actor: the client restarts from the first page.
func CursorStale() *apperr.Error {
	e := fieldErr("after", CodeCursorStale, "The cursor points at a customer that is gone; start again.")
	e.MessageKey, e.Fields[0].MessageKey = "error.cursor_stale", "error.cursor_stale"
	return e
}

// BadCursor is the 422 of a cursor that is not ours, not for this query or not for this actor.
func BadCursor() *apperr.Error {
	e := fieldErr("after", CodeCursorInvalid, "The cursor is not valid.")
	e.MessageKey, e.Fields[0].MessageKey = "error.cursor_invalid", "error.cursor_invalid"
	return e
}
