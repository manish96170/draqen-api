package cycles

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

type completeBody struct {
	DefaultAction Action `json:"default_action"`
	Overrides     []struct {
		IssueID uuid.UUID `json:"issue_id"`
		Action  Action    `json:"action"`
	} `json:"overrides"`
	TargetCycleID    *uuid.UUID `json:"target_cycle_id"`
	CreateReviewNote *bool      `json:"create_review_note"`
}

// readComplete parses the body of completeCycle (CycleCompleteRequest); an unknown action is 422 validation_failed.
func readComplete(r *router.Request) (CompleteInput, error) {
	var b completeBody
	if err := r.Bind(&b); err != nil {
		return CompleteInput{}, err
	}
	in := CompleteInput{DefaultAction: b.DefaultAction, TargetCycleID: b.TargetCycleID, CreateReviewNote: b.CreateReviewNote == nil || *b.CreateReviewNote,
		Overrides: make(map[uuid.UUID]Action, len(b.Overrides))}
	if len(b.Overrides) > MaxOverrides {
		return in, invalid("overrides", "too_many", "Too many overrides.")
	}
	for _, o := range b.Overrides {
		if _, dup := in.Overrides[o.IssueID]; dup {
			return in, invalid("overrides", "duplicate", "An issue appears twice in overrides.")
		}
		in.Overrides[o.IssueID] = o.Action
	}
	return in, checkInput(in)
}
