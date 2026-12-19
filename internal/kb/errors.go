package kb

import (
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// Problem codes carried in extensions.code (or fields[].code) and their i18n message keys (RULE-37).
const (
	CodeSlugTaken           = "slug_taken"
	CodeSlugReserved        = "kb.slug_reserved"
	CodeCategoryCycle       = "kb.category_cycle"
	CodeCategoryDepth       = "kb.category_depth"
	CodeCategoryNotEmpty    = "kb.category_not_empty"
	CodeScopesNeedCustomers = "kb.scopes_need_customers_audience"
	KeySlugTaken            = "kb.error.slug_taken"
	KeySlugReserved         = "kb.error.slug_reserved"
	KeyCategoryCycle        = "kb.error.category_cycle"
	KeyCategoryDepth        = "kb.error.category_depth"
	KeyCategoryNotEmpty     = "kb.error.category_not_empty"
	KeyScopesNeedCustomers  = "kb.error.scopes_need_customers"
	KeyNotFound             = "kb.error.not_found"
	KeyVersionConflict      = "kb.error.version_conflict"
)

func field(path, code, key, msg string) *apperr.Error {
	e := apperr.Validation(apperr.FieldError{Path: path, Code: code, MessageKey: key, Message: msg})
	e.MessageKey, e.Status = key, http.StatusUnprocessableEntity
	return e
}

// SlugTaken is 409 conflict with extensions.code=slug_taken (RULE-1, RULE-12); the client sends a new slug.
func SlugTaken(slug string) *apperr.Error {
	e := apperr.New(apperr.CodeConflict, KeySlugTaken, "slug", slug)
	e.Extensions = map[string]any{"code": CodeSlugTaken}
	return e
}

// SlugReserved is 422 validation_failed on field path for a slug that equals a reserved word (RULE-14).
func SlugReserved(path, slug string) *apperr.Error {
	return field(path, CodeSlugReserved, KeySlugReserved, "The slug "+slug+" is reserved.")
}

// CategoryCycle is 422 for a move under the category's own descendant (RULE-15).
func CategoryCycle() *apperr.Error {
	return field("parent_id", CodeCategoryCycle, KeyCategoryCycle, "A category cannot move under its own descendant.")
}

// CategoryDepth is 422 when the move or create would exceed MaxCategoryDepth (RULE-15).
func CategoryDepth() *apperr.Error {
	return field("parent_id", CodeCategoryDepth, KeyCategoryDepth, "Categories are at most 3 levels deep.")
}

// CategoryNotEmpty is 409 for a delete of a category that has live children or articles (RULE-15).
func CategoryNotEmpty() *apperr.Error {
	e := apperr.New(apperr.CodeConflict, KeyCategoryNotEmpty)
	e.Extensions = map[string]any{"code": CodeCategoryNotEmpty}
	return e
}

// ScopesNeedCustomers is 422 for scopes on an audience other than customers (RULE-3).
func ScopesNeedCustomers() *apperr.Error {
	return field("audience_scopes", CodeScopesNeedCustomers, KeyScopesNeedCustomers, "Scopes need the customers audience.")
}

// NotFound is the 404 of every KB entity; a row the viewer may not see answers the same (no existence leak).
func NotFound(entity string) *apperr.Error {
	e := apperr.NotFound(entity)
	e.MessageKey = KeyNotFound
	return e
}

// VersionConflict is 409 with the current object in extensions.current (RULE-11).
func VersionConflict(current any) *apperr.Error {
	e := apperr.Conflict(current)
	e.MessageKey = KeyVersionConflict
	return e
}
