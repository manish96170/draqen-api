// kb:authoring

package article

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

var (
	ErrBadDeps     = errors.New("article: missing required dependency")
	ErrNoWorkspace = errors.New("article: the actor has no workspace")
	ErrNoCursorKey = errors.New("article: cursor key not configured")
)

func fieldErr(path, code, msg string) *apperr.Error {
	return apperr.Validation(apperr.FieldError{Path: path, Code: code, Message: msg})
}

// RULE-4 and RULE-37 name the gate code kb.audience_exceeds_category and the key kb.error.audience_exceeds_category; PATCH answers 422 for a
// published article (the publish gate is KB-07).
const (
	CodeAudienceExceeds = "kb.audience_exceeds_category"
	KeyAudienceExceeds  = "kb.error.audience_exceeds_category"
	CodeCategoryNeeded  = "kb.category_required_for_public"
	KeyCategoryNeeded   = "kb.error.category_required_public"
	CodeTranslationDup  = "kb.translation_exists"
	KeyTranslationDup   = "kb.error.translation_exists"
	CodeBadCategory     = "kb.category_unavailable"
	KeyBadCategory      = "kb.error.category_unavailable"
)

func unprocessable(path, code, key, msg string) *apperr.Error {
	e := fieldErr(path, code, msg)
	e.MessageKey, e.Status = key, http.StatusUnprocessableEntity
	e.Fields[0].MessageKey = key
	return e
}

// AudienceExceedsCategory is the 422 of RULE-4: the article would be wider than its category chain.
func AudienceExceedsCategory(article, category string) *apperr.Error {
	e := unprocessable("audience", CodeAudienceExceeds, KeyAudienceExceeds, fmt.Sprintf("An article of audience %s cannot sit in a %s category.", article, category))
	e.Params = map[string]any{"article": article, "category": category}
	return e
}

// CategoryRequiredForPublic is the 422 of RULE-5: a public article needs a category.
func CategoryRequiredForPublic() *apperr.Error {
	return unprocessable("category_id", CodeCategoryNeeded, KeyCategoryNeeded, "A public article needs a category.")
}

// CategoryUnavailable is the 422 for a category that does not exist, is deleted or is archived.
func CategoryUnavailable() *apperr.Error {
	return unprocessable("category_id", CodeBadCategory, KeyBadCategory, "The category does not exist or is archived.")
}

// TranslationExists is the 409 of RULE-28: a language exists once per translation group.
func TranslationExists() *apperr.Error {
	e := apperr.New(apperr.CodeConflict, KeyTranslationDup)
	e.Extensions = map[string]any{"code": CodeTranslationDup}
	return e
}

// BadCursor is the 400 validation_failed (cursor_invalid) of a cursor that is not ours, not for this query, or from another viewer class.
func BadCursor() *apperr.Error {
	e := fieldErr("after", "cursor_invalid", "The cursor is not valid.")
	e.MessageKey, e.Fields[0].MessageKey = "error.cursor_invalid", "error.cursor_invalid"
	return e
}

// ErrBusy is returned when a write lost the race for its lock set (the category of the article changed while the locks were taken) too often.
// The handler must map ErrBusy (and category.ErrScopesBusy) to 409/503 with a retry hint, not to a 500.
var ErrBusy = errors.New("article: write retried too often")

var errRetry = errors.New("article: lock set changed, retry")
