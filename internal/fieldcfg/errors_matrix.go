package fieldcfg

import (
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// invalidAt is the 422 of a semantic failure at one path (400 stays for malformed bodies, which the router renders). Codes are the generic
// ones of the approved table (B88): invalid, invalid_enum, invalid_uuid, invalid_type, too_large, too_many_items, required, duplicate,
// unknown_reference, too_long.
func invalidAt(path, code, msg string) *apperr.Error {
	e := apperr.Validation(apperr.FieldError{Path: path, Code: code, Message: msg})
	e.Status = http.StatusUnprocessableEntity
	return e
}
