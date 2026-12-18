// kb:authoring

package category

import (
	"errors"
	"fmt"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

var (
	ErrBadDeps     = errors.New("category: missing required dependency")
	ErrNoWorkspace = errors.New("category: the actor has no workspace")
)

func fieldErr(path, code, msg string) *apperr.Error {
	return apperr.Validation(apperr.FieldError{Path: path, Code: code, Message: msg})
}

// CodeAudienceNarrower is the 422 of a category audience narrower than its published articles (RULE-4, updateKbCategory).
const CodeAudienceNarrower = "kb.category_audience_narrower"

// AudienceNarrower is that 422; n is the number of published articles that would exceed the category.
func AudienceNarrower(n int) *apperr.Error {
	return fieldErr("audience", CodeAudienceNarrower, fmt.Sprintf("%d published articles are wider than this audience; move them first.", n))
}
