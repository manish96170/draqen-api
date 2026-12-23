package customers

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

const (
	evMerged        = "customer.merged"
	evMergeReverted = "customer.merge_reverted"
	evMergeFinal    = "customer.merge_finalized"
)

// MergeRef names a merge. The target customer is the entity and the ordering scope of every merge event.
type MergeRef struct{ MergeID, SourceID, TargetID uuid.UUID }

// MergeMoved counts what a merge moved (merged) or restored (merge_reverted: Members too); Skipped counts target-wins conflicts.
type MergeMoved struct {
	Contacts int `json:"contacts"`
	Tickets  int `json:"tickets"`
	Requests int `json:"requests"`
}

type MergeRestored struct {
	MergeMoved
	Members int `json:"members"`
}

type MergeSkipped struct {
	Domains  int `json:"domains"`
	Contacts int `json:"contacts"`
}

// mergeEvent builds a merge event with no change_log row; EventMerged and EventMergeReverted add the target update. The catalogue also wants a source removal
// (merged) and a source creation (merge_reverted) in the change log: events.Event carries ONE ChangeSpec and Unit stages one row per Emit, so a second row
// needs a platform change (lane A): pending (QD-8). customer.merge_finalized has RT too, so it stages an update of the target.
func mergeEvent(typ string, m MergeRef, state string, payload map[string]any) events.Event {
	payload["merge_id"], payload["source_customer_id"], payload["target_customer_id"] = m.MergeID, m.SourceID, m.TargetID
	ent := events.EntityRef{Type: EntityType, ID: m.TargetID}
	e := internalEvent(typ, ent, m.TargetID, "customer_merge:"+m.MergeID.String()+":"+state, payload)
	return withAudit(e, "security", "security", nil)
}

// EventMerged is customer.merged (idempotency customer_merge:{merge_id}:merged). undo_until is the same instant as revert_until.
func EventMerged(m MergeRef, moved MergeMoved, skipped MergeSkipped, fieldChoices json.RawMessage, undoUntil time.Time) events.Event {
	e := mergeEvent(evMerged, m, "merged", map[string]any{"moved": moved, "revert_until": undoUntil, "undo_until": undoUntil, "skipped": skipped,
		"field_choices": rawOrNull(fieldChoices)})
	return withChange(e, EntityType, "update")
}

// EventMergeReverted is customer.merge_reverted (customer_merge:{merge_id}:undone).
func EventMergeReverted(m MergeRef, restored MergeRestored, skippedConflicts int) events.Event {
	e := mergeEvent(evMergeReverted, m, "undone", map[string]any{"restored": restored, "skipped_conflicts": skippedConflicts})
	return withChange(e, EntityType, "update")
}

// EventMergeFinalized is customer.merge_finalized (customer_merge:{merge_id}:finalized).
func EventMergeFinalized(m MergeRef, finalizedAt time.Time) events.Event {
	return withChange(mergeEvent(evMergeFinal, m, "finalized", map[string]any{"finalized_at": finalizedAt}), EntityType, "update")
}
