package draft

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// Codes of OpError (validation_failed fields). They are op-time rejections; publish validation codes live in internal/workflow/validate.
const (
	CodeOpUnknown          = "workflow.op_unknown"
	CodeArgsInvalid        = "workflow.op_args_invalid"
	CodeIDInUse            = "workflow.id_in_use"
	CodeStatusNotFound     = "workflow.status_not_found"
	CodeTransitionNotFound = "workflow.transition_not_found"
	CodeTooManyStatuses    = "workflow.too_many_statuses"
	CodeRemoveDefault      = "workflow.remove_default_status"
	CodeRemoveNeedsPlan    = "workflow.status_remove_needs_plan"
	CodeEdgeInvalid        = "workflow.transition_invalid"
	CodeEdgeDuplicate      = "workflow.transition_duplicate"
	CodeSystemKeyTaken     = "workflow.system_key_taken"
	CodeNameInUse          = "workflow.status_name_in_use"
)

// OpError is the rejection of one op. Path is relative to the op (/args/...), the patch service prefixes /ops/<i>.
type OpError struct{ Code, Path, Message string }

func (e *OpError) Error() string { return fmt.Sprintf("%s %s: %s", e.Code, e.Path, e.Message) }

func opErr(code, path, format string, a ...any) error {
	return &OpError{Code: code, Path: path, Message: fmt.Sprintf(format, a...)}
}

// ErrBadDoc: the stored document is not a workflow draft document.
var ErrBadDoc = errors.New("draft: not a workflow draft document")

// ErrBadDeps: New was given a nil required port.
var ErrBadDeps = errors.New("draft: service needs an authorizer, a config engine and a live reader")

// Invalid is validation_failed answered as 422: F06 RULE-1 and contract/workflow*.yaml say 422 for a draft, publish or restore that is well formed
// but refused on its content. Malformed requests (bad uuid, bad query parameter, missing body field) stay 400.
func Invalid(fields ...apperr.FieldError) *apperr.Error {
	e := apperr.Validation(fields...)
	e.Status = http.StatusUnprocessableEntity
	return e
}
