package customers

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

const evIssueVisibility = "issue.visibility_changed"

// EventIssueVisibilityChanged is issue.visibility_changed as the visibility recompute job emits it (cause customer_settings, F14 5.1): the batch of a
// recompute is one event per issue. The catalogue says the audience is customer-side and its payload lists the customer ids before and after; those lists
// are the issue module's contract, so this constructor takes them as given and F14 passes none of its own beyond the catalogue's.
func EventIssueVisibilityChanged(issue uuid.UUID, version int, visible, previous bool, before, after []uuid.UUID) events.Event {
	v := version
	p := map[string]any{"v": 1, "is_visible_to_customer": visible, "previous": previous, "cause": "customer_settings",
		"customer_ids_before": nonNil(before), "customer_ids_after": nonNil(after)}
	return events.Event{Type: evIssueVisibility, Entity: events.EntityRef{Type: "issue", ID: issue, Version: &v}, Scope: events.Scope{IssueID: issue}, Payload: p,
		UpdatedFrom: map[string]any{"is_visible_to_customer": previous}, Visibility: "internal", Audience: events.Audience{Internal: true},
		IdempotencyKey: events.IKVersion(issue, version)}
}
