package draft

import (
	"errors"
	"fmt"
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
	CodeNumberRange        = "draft.number_out_of_range"
	CodeOrderExhausted     = "workflow.sort_key_exhausted"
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
