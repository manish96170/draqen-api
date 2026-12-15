package publish

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// Revival is the verdict on the statuses of a document that the live workflow does not have (RULE-58).
type Revival struct {
	Revive  map[uuid.UUID]bool // soft-deleted rows of this workflow that may come back
	Blocked []uuid.UUID        // rows that cannot: another workflow's, or named by a plan that is still to run
}

// Classify looks up every status of next that is missing from live. An id without a row is new. A row that is soft-deleted in this workflow
// and not named by a plan that is still to run is revived; every other existing row blocks, in document order.
func Classify(ctx context.Context, q db.Querier, r Reader, ws, wf uuid.UUID, live, next draft.Doc) (Revival, error) {
	inLive := map[uuid.UUID]bool{}
	for _, s := range live.Statuses {
		inLive[s.ID] = true
	}
	var ask []uuid.UUID
	for _, s := range next.Statuses {
		if !inLive[s.ID] {
			ask = append(ask, s.ID)
		}
	}
	states, err := r.StatusStates(ctx, q, ws, ask)
	if err != nil {
		return Revival{}, err
	}
	out := Revival{Revive: map[uuid.UUID]bool{}}
	for _, id := range ask {
		st, ok := states[id]
		switch {
		case !ok:
		case st.Workflow == wf && st.Deleted && !st.Planned:
			out.Revive[id] = true
		default:
			out.Blocked = append(out.Blocked, id)
		}
	}
	return out, nil
}

// restoreError is the 422 of RULE-58 listing the statuses that cannot come back.
func restoreError(blocked []uuid.UUID) error {
	f := make([]apperr.FieldError, 0, len(blocked))
	for _, id := range blocked {
		f = append(f, apperr.FieldError{Path: "/statuses/" + id.String(), Code: CodeRestoreDeleted, Message: "validation." + CodeRestoreDeleted})
	}
	return apperr.Validation(f...)
}

// split moves the revived statuses of the plan from StatusAdded to StatusRevived.
func (p *Plan) split(rev Revival) {
	added := p.StatusAdded[:0:0]
	for _, s := range p.StatusAdded {
		if rev.Revive[s.ID] {
			p.StatusRevived = append(p.StatusRevived, s)
			continue
		}
		added = append(added, s)
	}
	p.StatusAdded = added
}
