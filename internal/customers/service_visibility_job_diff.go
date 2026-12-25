package customers

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// visDiff is the comparison of the settings a job was queued with against the customer's current row, as the two sides of the flip scan.
type visDiff struct {
	from, to VisSide
	changed  bool
}

func (d visDiff) any() bool { return d.changed }

func hasFilter(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && string(t) != "null"
}

// compile is FAIL CLOSED: a filter the compiler now rejects (its whitelist moved since the filter was saved) fails the job with the compiler's error, so the
// queue retries and then dead-letters it, visibly. Treating the filter as "matches nothing" would announce a loss for every shared issue, and "matches
// everything" a gain: both are wrong tombstones to customer clients, so no event is better than a guessed one.
func (j VisibilityJob) compile(ctx context.Context, q db.Querier, ws uuid.UUID, filter json.RawMessage) (f VisSide, err error) {
	if !hasFilter(filter) {
		return f, nil
	}
	if j.Compiler == nil {
		return f, ErrNoFilterCompiler
	}
	f.Filter, err = j.Compiler.Fragment(ctx, q, ws, filter, "i")
	return f, err
}

// diff reads the CURRENT settings from the locked row, never from the payload; only the previous side comes from the payload. Sides that are equal give no
// work: a job of a save that changed only the mode or the assignee display scans nothing.
func (j VisibilityJob) diff(ctx context.Context, q db.Querier, ws uuid.UUID, prev VisibilitySettings, cur Customer) (visDiff, error) {
	d := visDiff{changed: !sameJSON(prev.Filter, cur.VisibilityFilter) || !sameUUID(prev.HideLabelID, cur.HideLabelID)}
	if !d.changed {
		return d, nil
	}
	var err error
	if d.from, err = j.compile(ctx, q, ws, prev.Filter); err != nil {
		return d, err
	}
	if d.to, err = j.compile(ctx, q, ws, cur.VisibilityFilter); err != nil {
		return d, err
	}
	d.from.HideLabel, d.to.HideLabel = prev.HideLabelID, cur.HideLabelID
	return d, nil
}

// events turns the flipped rows of a page into events: the cause is the hide label when the label decided the flip, else the filter.
func (d visDiff) events(rows []FlipRow, customer uuid.UUID, version, attempt int) []events.Event {
	var out []events.Event
	for _, r := range rows {
		if !r.Flipped() {
			continue
		}
		cause := CauseCustomerFilter
		if r.HiddenBefore != r.HiddenAfter {
			cause = CauseHideLabel
		}
		out = append(out, EventIssueVisibilityChanged(IssueVisibility{IssueID: r.ID, CustomerID: customer, Visible: r.After, Previous: r.Before, Cause: cause, Version: version, Attempt: attempt}))
	}
	return out
}
