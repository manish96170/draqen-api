package draft_test

import (
	"reflect"
	"testing"

	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// A replay of the same batch against the document it produced must not add anything, with no client ids and a fresh id source each time.
func TestNoIDReplayConverges(t *testing.T) {
	d := base(t)
	d = mustApply(t, d, op("transition.upsert", m{"id": id(20), "from_status_id": id(1), "to_status_id": id(2)}))
	ops := []draft.Op{
		op("status.add", m{"name_i18n": m{"en": "Review"}, "category": "started"}),
		op("transition.upsert", m{"from_status_id": id(2), "to_status_id": id(3)}),
		op("gate.upsert", m{"transition_id": id(20), "gate_type": "comment_required", "config": m{"min_length": 5}}),
		op("gate.upsert", m{"transition_id": id(20), "gate_type": "required_fields", "config": m{"fields": []m{{"field": "x"}}}, "position": 4}),
		op("transition.bulk_set", m{"mode": "linear"}),
		op("acl.set", m{"transition_id": id(20), "access_mode": "everyone", "entries": []m{}}),
	}
	once, err := draft.ApplyAll(d, ops, env())
	if err != nil {
		t.Fatal(err)
	}
	twice, err := draft.ApplyAll(once, ops, env())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(once, twice) {
		t.Fatalf("replay changed the draft:\n%+v\n%+v", once.Statuses, twice.Statuses)
	}
}

func TestNoIDAddConflictsOnDifferentContent(t *testing.T) {
	d := base(t)
	wantCode(t, d, op("status.add", m{"name_i18n": m{"en": "STARTED"}, "category": "started", "color": "#010203"}), draft.CodeNameInUse)
	same := mustApply(t, d, op("status.add", m{"name_i18n": m{"en": "started"}, "category": "started"}))
	if len(same.Statuses) != len(d.Statuses) {
		t.Fatal("identical content is the replay no-op")
	}
}
