package draft_test

import (
	"reflect"
	"testing"

	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

func TestTransitionUpsertAndRemove(t *testing.T) {
	d := base(t)
	d = mustApply(t, d, op("transition.upsert", m{"id": id(20), "from_status_id": id(1), "to_status_id": id(2), "access_mode": "restricted"}))
	again := mustApply(t, d, op("transition.upsert", m{"id": id(20), "from_status_id": id(1), "to_status_id": id(2), "access_mode": "restricted"}))
	if !reflect.DeepEqual(d, again) {
		t.Fatal("upsert is not idempotent")
	}
	d = mustApply(t, d, op("transition.upsert", m{"from_status_id": id(1), "to_status_id": id(2), "is_enabled": false}))
	if len(d.Transitions) != 1 || d.Transitions[0].IsEnabled || d.Transitions[0].AccessMode != "restricted" {
		t.Fatalf("update by endpoints: %+v", d.Transitions)
	}
	d = mustApply(t, d, op("transition.upsert", m{"from_status_id": nil, "to_status_id": id(3)}))
	if len(d.Transitions) != 2 {
		t.Fatal("wildcard edge")
	}
	wantCode(t, d, op("transition.upsert", m{"from_status_id": id(2), "to_status_id": id(2)}), draft.CodeEdgeInvalid)
	wantCode(t, d, op("transition.upsert", m{"from_status_id": id(2), "to_status_id": id(99)}), draft.CodeStatusNotFound)
	wantCode(t, d, op("transition.upsert", m{"to_status_id": id(2)}), draft.CodeArgsInvalid)
	wantCode(t, d, op("transition.upsert", m{"from_status_id": id(2), "to_status_id": id(3), "access_mode": "x"}), draft.CodeArgsInvalid)
	wantCode(t, d, op("transition.upsert", m{"id": id(20), "from_status_id": id(2), "to_status_id": id(3)}), draft.CodeIDInUse)
	wantCode(t, d, op("transition.upsert", m{"id": id(21), "from_status_id": id(1), "to_status_id": id(2)}), draft.CodeEdgeDuplicate)
	d = mustApply(t, d, op("transition.remove", m{"id": id(20)}))
	d = mustApply(t, d, op("transition.remove", m{"id": id(20)}))
	if len(d.Transitions) != 1 {
		t.Fatal("remove")
	}
}

func edges(d draft.Doc) (n int) {
	for _, t := range d.Transitions {
		if t.IsEnabled {
			n++
		}
	}
	return
}

func TestBulkSet(t *testing.T) {
	d := base(t)
	all := mustApply(t, d, op("transition.bulk_set", m{"cells": []any{}, "mode": "allow_all"}))
	if edges(all) != 12 {
		t.Fatalf("allow_all: %d", edges(all))
	}
	lin := mustApply(t, d, op("transition.bulk_set", m{"mode": "linear"}))
	if edges(lin) != 6 { // 3 + 2 + 1 forward pairs
		t.Fatalf("linear: %d", edges(lin))
	}
	lin2 := mustApply(t, lin, op("transition.bulk_set", m{"mode": "linear"}))
	if !reflect.DeepEqual(lin, lin2) {
		t.Fatal("linear is not idempotent")
	}
	off := mustApply(t, lin, op("transition.bulk_set", m{"cells": []m{{"from_status_id": id(1), "to_status_id": id(2), "enabled": false}}}))
	if edges(off) != edges(lin)-1 || len(off.Transitions) != len(lin.Transitions) {
		t.Fatal("a disabled cell keeps the edge (ACL and gates survive)")
	}
	cleared := mustApply(t, all, op("transition.bulk_set", m{"mode": "clear"}))
	if len(cleared.Transitions) != 0 {
		t.Fatal("clear")
	}
	wantCode(t, d, op("transition.bulk_set", m{}), draft.CodeArgsInvalid)
	wantCode(t, d, op("transition.bulk_set", m{"mode": "weird"}), draft.CodeArgsInvalid)
	wantCode(t, d, op("transition.bulk_set", m{"cells": []m{{"from_status_id": id(1), "to_status_id": id(1), "enabled": true}}}), draft.CodeEdgeInvalid)
}
