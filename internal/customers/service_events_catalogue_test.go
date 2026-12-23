package customers

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen/eventcat"
)

// addendumKeys are the only keys a constructor may emit beyond the catalogue row. Each cites its source; there is no other override.
var addendumKeys = map[string][]string{
	"customer.health_changed":     {"window_days", "fx_version", "missing"},               // addenda/F14-events.md B
	"customer.visibility_changed": {"team_id", "settings_changed"},                        // addenda/F14-events.md B
	"customer.contact_added":      {"source", "status"},                                   // addenda/F14-events.md B
	"customer.contact_updated":    {"source", "status"},                                   // addenda/F14-events.md B
	"customer.merged":             {"merge_id", "field_choices", "skipped", "undo_until"}, // addenda/F14-events.md B
	"customer.merge_reverted":     {"merge_id", "restored", "skipped_conflicts"},          // addenda/F14-events.md B
	"customer.note_added":         {"mention_user_ids"},                                   // events.md 4.2: the `mention` notification reads mention_user_ids
}

func TestEveryEventConstructorMatchesTheCatalogue(t *testing.T) {
	seen := map[string]bool{}
	for _, ev := range constructorCases() {
		seen[ev.Type] = true
		sp := catalogueSpec(t, ev.Type)
		if ev.Type == "customer.contact_updated" || ev.Type == evNoteUpdated || ev.Type == evRequestUpdated || ev.Type == evTierUpdated {
			sp = inheritEllipsis(t, ev.Type, sp)
		}
		checkObject(t, ev.Type, payloadMap(t, ev.Payload), sp.Fields, addendumKeys[ev.Type], sp.Alt)
		if cat, ok := eventcat.Lookup(ev.Type); !ok || cat.Audit && ev.Audit == nil {
			t.Errorf("%s: not in eventcat, or the catalogue requires an audit row", ev.Type)
		}
		if ev.Visibility != "internal" || !ev.Audience.Internal || len(ev.Audience.Customers) != 0 || ev.IdempotencyKey == "" {
			t.Errorf("%s: visibility %q audience %+v key %q", ev.Type, ev.Visibility, ev.Audience, ev.IdempotencyKey)
		}
		if raw, _ := json.Marshal(ev.Payload); strings.Contains(string(raw), "customer_ids") {
			t.Errorf("%s lists customer ids", ev.Type)
		}
	}
	for _, typ := range f14Events {
		if !seen[typ] {
			t.Errorf("%s has no constructor case", typ)
		}
	}
}

// inheritEllipsis: `contact …`, `request …`, `tier …` and `note …` mean the snapshot of the created event, so the nested keys come from that entry.
func inheritEllipsis(t *testing.T, typ string, sp spec) spec {
	base := map[string]string{"customer.contact_updated": "customer.contact_added", evNoteUpdated: evNoteAdded, evRequestUpdated: evRequestCreated, evTierUpdated: evTierCreated}[typ]
	b := catalogueSpec(t, base)
	for k, f := range sp.Fields {
		if bf, ok := b.Fields[k]; ok && f.Nested == nil {
			sp.Fields[k] = bf
		}
	}
	return sp
}

func TestConstructorKeysAndEmptyLists(t *testing.T) {
	id, write := uuid.New(), uuid.New()
	m := MergeRef{MergeID: write, SourceID: uuid.New(), TargetID: id}
	if k := EventMerged(m, MergeMoved{}, MergeSkipped{}, nil, time.Now()).IdempotencyKey; k != "customer_merge:"+write.String()+":merged" {
		t.Errorf("merged key %s", k)
	}
	if k := EventMergeReverted(m, MergeRestored{}, 0).IdempotencyKey; k != "customer_merge:"+write.String()+":undone" {
		t.Errorf("reverted key %s", k)
	}
	if k := EventMergeFinalized(m, time.Now()).IdempotencyKey; k != "customer_merge:"+write.String()+":finalized" {
		t.Errorf("finalized key %s", k)
	}
	raw, _ := json.Marshal(EventCustomerUpdated(Customer{ID: id}, nil).Payload)
	if !strings.Contains(string(raw), `"changed":[]`) {
		t.Errorf("changed is not []: %s", raw)
	}
	raw, _ = json.Marshal(EventNote(evNoteAdded, "create", NoteRow{ID: id}, write, nil).Payload)
	if !strings.Contains(string(raw), `"mention_user_ids":[]`) {
		t.Errorf("mentions is not []: %s", raw)
	}
	if a, b := EventNote(evNoteAdded, "create", NoteRow{ID: id}, uuid.New(), nil), EventNote(evNoteAdded, "create", NoteRow{ID: id}, uuid.New(), nil); a.IdempotencyKey == b.IdempotencyKey {
		t.Error("two writes share a note key")
	}
}
