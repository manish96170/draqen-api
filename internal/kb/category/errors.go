// kb:authoring

package category

import (
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

var (
	ErrBadDeps     = errors.New("category: missing required dependency")
	ErrNoWorkspace = errors.New("category: the actor has no workspace")
)

func fieldErr(path, code, msg string) *apperr.Error {
	return apperr.Validation(apperr.FieldError{Path: path, Code: code, Message: msg})
}
