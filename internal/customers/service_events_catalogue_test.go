package customers

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen/eventcat"
)

func TestEveryEventConstructorMatchesTheCatalogue(t *testing.T) {
	cases := constructorCases()
	seen := map[string]bool{}
	for _, tc := range cases {
		ev := tc.ev
		seen[ev.Type] = true
		want := append(catalogueKeys(t, ev.Type), tc.added...)
		if ev.Type == evNoteAdded || ev.Type == evNoteUpdated || ev.Type == evNoteDeleted {
			want = append(want[:0:0], tc.added...)
			want = append(want, map[bool]string{true: "note_id", false: "note"}[ev.Type == evNoteDeleted])
		}
		if ev.Type == evContactUpdated {
			want = append(want, "contact")
		}
		if ev.Type == evTierUpdated || ev.Type == evHealthConfig {
			want = slices.DeleteFunc(want, func(k string) bool { return k == "updated_from" })
		}
		slices.Sort(want)
		want = slices.Compact(want)
		if got := payloadKeys(t, ev); !slices.Equal(got, want) {
			t.Errorf("%s: payload keys %v, catalogue %v", ev.Type, got, want)
		}
		if _, ok := eventcat.Lookup(ev.Type); !ok {
			t.Errorf("%s is not in eventcat", ev.Type)
		}
		if ev.Visibility != "internal" || !ev.Audience.Internal || len(ev.Audience.Customers) != 0 || ev.IdempotencyKey == "" {
			t.Errorf("%s: visibility %q audience %+v key %q", ev.Type, ev.Visibility, ev.Audience, ev.IdempotencyKey)
		}
		if cat, _ := eventcat.Lookup(ev.Type); cat.Audit && ev.Audit == nil {
			t.Errorf("%s: the catalogue requires an audit row", ev.Type)
		}
		raw, _ := json.Marshal(ev.Payload)
		if strings.Contains(string(raw), "customer_ids\":[") && ev.Type != evIssueVisibility {
			t.Errorf("%s lists customer ids", ev.Type)
		}
	}
	for _, typ := range f14Events {
		if !seen[typ] {
			t.Errorf("%s has no constructor case", typ)
		}
	}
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
