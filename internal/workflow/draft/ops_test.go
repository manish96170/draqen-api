package draft_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

func id(n int) uuid.UUID { return uuid.MustParse(fmt.Sprintf("00000000-0000-4000-8000-%012d", n)) }

var nextID = 100

func env() draft.Env { return draft.Env{NewID: func() uuid.UUID { nextID++; return id(nextID) }} }

func op(name string, args any) draft.Op {
	raw, _ := json.Marshal(args)
	return draft.Op{Op: name, Args: raw}
}

type m = map[string]any

func mustApply(t *testing.T, d draft.Doc, o draft.Op) draft.Doc {
	t.Helper()
	out, err := draft.Apply(d, o, env())
	if err != nil {
		t.Fatalf("%s: %v", o.Op, err)
	}
	return out
}

func wantCode(t *testing.T, d draft.Doc, o draft.Op, code string) {
	t.Helper()
	out, err := draft.Apply(d, o, env())
	var oe *draft.OpError
	if !errors.As(err, &oe) || oe.Code != code {
		t.Fatalf("%s: want %s, got %v", o.Op, code, err)
	}
	if !reflect.DeepEqual(out, d) {
		t.Fatalf("%s: a failed op changed the document", o.Op)
	}
}

func base(t *testing.T) draft.Doc {
	t.Helper()
	d := draft.Doc{V: 1}
	for i, c := range []string{"backlog", "started", "completed", "canceled"} {
		d = mustApply(t, d, op("status.add", m{"id": id(i + 1), "name_i18n": m{"en": c}, "category": c}))
	}
	return mustApply(t, d, op("status.update", m{"id": id(1), "is_default": true}))
}

func TestStatusAddOrderAndCap(t *testing.T) {
	d := base(t)
	if len(d.Statuses) != 4 || d.Statuses[0].ID != id(1) || d.Statuses[3].ID != id(4) {
		t.Fatalf("order: %+v", d.Statuses)
	}
	d = mustApply(t, d, op("status.add", m{"name_i18n": m{"en": "mid"}, "category": "started", "after_status_id": id(1)}))
	if d.Statuses[1].NameI18n["en"] != "mid" || d.Statuses[1].Color != "#8A8F98" {
		t.Fatalf("insert after: %+v", d.Statuses)
	}
	for i := len(d.Statuses); i < draft.MaxStatuses; i++ {
		d = mustApply(t, d, op("status.add", m{"name_i18n": m{"en": fmt.Sprint("s", i)}, "category": "started"}))
	}
	wantCode(t, d, op("status.add", m{"name_i18n": m{"en": "x"}, "category": "started"}), draft.CodeTooManyStatuses)
}

func TestStatusAddRejects(t *testing.T) {
	d := base(t)
	wantCode(t, d, op("status.add", m{"name_i18n": m{"en": "x"}, "category": "nope"}), draft.CodeArgsInvalid)
	wantCode(t, d, op("status.add", m{"name_i18n": m{"en": "x"}, "category": "started", "color": "red"}), draft.CodeArgsInvalid)
	wantCode(t, d, op("status.add", m{"name_i18n": m{}, "category": "started"}), draft.CodeArgsInvalid)
	wantCode(t, d, op("status.add", m{"name_i18n": m{"en": "x"}, "category": "started", "extra": 1}), draft.CodeArgsInvalid)
	wantCode(t, d, op("status.add", m{"id": id(1), "name_i18n": m{"en": "other"}, "category": "started"}), draft.CodeIDInUse)
	wantCode(t, d, op("status.add", m{"name_i18n": m{"en": "x"}, "category": "started", "after_status_id": id(99)}), draft.CodeStatusNotFound)
}

func TestStatusUpdateDefaultSwap(t *testing.T) {
	d := base(t)
	d = mustApply(t, d, op("status.add", m{"id": id(5), "name_i18n": m{"en": "todo"}, "category": "unstarted"}))
	d = mustApply(t, d, op("status.update", m{"id": id(5), "is_default": true}))
	n := 0
	for _, s := range d.Statuses {
		if s.IsDefault {
			n++
			if s.ID != id(5) {
				t.Fatal("wrong default")
			}
		}
	}
	if n != 1 {
		t.Fatalf("defaults: %d", n)
	}
	wantCode(t, d, op("status.update", m{"id": id(2), "is_default": true}), draft.CodeArgsInvalid)
	wantCode(t, d, op("status.update", m{"id": id(5), "category": "started"}), draft.CodeArgsInvalid)
	wantCode(t, d, op("status.update", m{"id": id(99)}), draft.CodeStatusNotFound)
}

func TestStatusUpdateSystemKey(t *testing.T) {
	d := base(t)
	d = mustApply(t, d, op("status.update", m{"id": id(4), "system_key": "duplicate", "customer_label": m{"en": "Closed"}}))
	if d.Statuses[3].SystemKey != "duplicate" || d.Statuses[3].CustomerLabel["en"] != "Closed" {
		t.Fatalf("%+v", d.Statuses[3])
	}
	wantCode(t, d, op("status.update", m{"id": id(3), "system_key": "duplicate"}), draft.CodeArgsInvalid)
	wantCode(t, d, op("status.update", m{"id": id(4), "category": "started"}), draft.CodeArgsInvalid)
	d = mustApply(t, d, op("status.add", m{"id": id(6), "name_i18n": m{"en": "x"}, "category": "canceled"}))
	wantCode(t, d, op("status.update", m{"id": id(6), "system_key": "duplicate"}), draft.CodeSystemKeyTaken)
	d = mustApply(t, d, op("status.update", m{"id": id(4), "system_key": nil, "customer_label": nil}))
	if d.Statuses[3].SystemKey != "" || d.Statuses[3].CustomerLabel != nil {
		t.Fatal("not cleared")
	}
}

func TestReorder(t *testing.T) {
	d := base(t)
	d = mustApply(t, d, op("status.reorder", m{"id": id(4), "after_status_id": nil}))
	if d.Statuses[0].ID != id(4) {
		t.Fatalf("first: %+v", d.Statuses)
	}
	d = mustApply(t, d, op("status.reorder", m{"id": id(4), "after_status_id": id(2)}))
	if d.Statuses[2].ID != id(4) {
		t.Fatalf("after 2: %v", ids(d))
	}
	wantCode(t, d, op("status.reorder", m{"id": id(4), "after_status_id": id(4)}), draft.CodeArgsInvalid)
	wantCode(t, d, op("status.reorder", m{"id": id(4), "after_status_id": id(77)}), draft.CodeStatusNotFound)
	again := mustApply(t, d, op("status.reorder", m{"id": id(4), "after_status_id": id(2)}))
	if !reflect.DeepEqual(ids(again), ids(d)) {
		t.Fatal("reorder is not idempotent")
	}
}

func ids(d draft.Doc) (out []string) {
	for _, s := range d.Statuses {
		out = append(out, s.ID.String()[30:])
	}
	return
}
