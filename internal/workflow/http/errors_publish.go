package workflowhttp

import (
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

// outcomeError turns the non-error outcomes of a publish into the problems of the contract: a moved base is the generic 409 conflict with extensions.current, a rejected
// document is 422 with the validation errors.
func outcomeError(r publish.PublishResult) error {
	switch r.Outcome {
	case config.OutcomePublished:
		return nil
	case config.OutcomeInvalid:
		f := make([]apperr.FieldError, 0, len(r.Validation.Errors))
		for _, i := range r.Validation.Errors {
			f = append(f, apperr.FieldError{Path: i.Path, Code: i.Code, Message: i.Message})
		}
		return draft.Invalid(f...)
	}
	e := apperr.Conflict(map[string]any{"draft_id": r.DraftID, "status": "conflicted"})
	e.Cause = config.ErrBaseConflict
	return e
}
