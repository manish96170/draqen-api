// kb:authoring

package category

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

var (
	ErrBadDeps     = errors.New("category: missing required dependency")
	ErrNoWorkspace = errors.New("category: the actor has no workspace")
)

func fieldErr(path, code, msg string) *apperr.Error {
	return apperr.Validation(apperr.FieldError{Path: path, Code: code, Message: msg})
}

// Narrowing a category below its published articles (RULE-4). RULE-37 names the i18n key kb.error.audience_exceeds_category and the gate
// code kb.audience_exceeds_category (F13 8.2.1); the contract only describes the 422, so the mapping is an OWNER confirmation.
const (
	CodeAudienceNarrower = "kb.audience_exceeds_category"
	KeyAudienceNarrower  = "kb.error.audience_exceeds_category"
)

// AudienceNarrower is the 422 of RULE-4; n is the number of published articles that would exceed the category.
func AudienceNarrower(n int) *apperr.Error {
	e := fieldErr("audience", CodeAudienceNarrower, fmt.Sprintf("%d published articles are wider than this audience; move them first.", n))
	e.MessageKey, e.Status = KeyAudienceNarrower, http.StatusUnprocessableEntity
	e.Fields[0].MessageKey = KeyAudienceNarrower
	e.Params = map[string]any{"count": n}
	return e
}

// CodeCategoryLimit is the 422 of RULE-16 (500 categories per workspace per language). RULE-16 and RULE-37 name no key for it, so the
// code is ours (OWNER item): kb.category_limit with the i18n key kb.error.category_limit.
const (
	CodeCategoryLimit = "kb.category_limit"
	KeyCategoryLimit  = "kb.error.category_limit"
)

// CategoryLimit is that 422.
func CategoryLimit() *apperr.Error {
	e := fieldErr("language", CodeCategoryLimit, fmt.Sprintf("A language has at most %d categories.", MaxCategoriesPerLanguage))
	e.MessageKey, e.Status = KeyCategoryLimit, http.StatusUnprocessableEntity
	e.Fields[0].MessageKey = KeyCategoryLimit
	return e
}
