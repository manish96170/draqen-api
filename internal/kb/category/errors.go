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

// ErrAudienceTooLarge fails a write whose event audience would exceed MaxAudienceTotal customers.
var ErrAudienceTooLarge = errors.New("category: the event audience exceeds the supported number of customers")

// AudienceNarrower is the 422 of RULE-4; n is the number of published articles that would exceed the category.
func AudienceNarrower(n int) *apperr.Error {
	e := fieldErr("audience", CodeAudienceNarrower, fmt.Sprintf("%d published articles are wider than this audience; move them first.", n))
	e.MessageKey, e.Status = KeyAudienceNarrower, http.StatusUnprocessableEntity
	e.Fields[0].MessageKey = KeyAudienceNarrower
	e.Params = map[string]any{"count": n}
	return e
}
