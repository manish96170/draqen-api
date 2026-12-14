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
		op("gate.upsert", m{"transition_id": id(20), "gate_type": "comment_required", "config": m{"min_length": 5}, "when_filter": m{"a": 1}}),
		op("transition.bulk_set", m{"mode": "linear"}),
		op("acl.set", m{"transition_id": id(20), "access_mode": "everyone", "entries": []m{}}),
	}
	once, err := draft.ApplyAll(d, ops, scoped())
	if err != nil {
		t.Fatal(err)
	}
	twice, err := draft.ApplyAll(once, ops, scoped())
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

func scoped() draft.Env {
	e := env()
	e.ReplayScope = id(900)
	return e
}

func gateOps(d draft.Doc, ops ...draft.Op) draft.Doc {
	out, err := draft.ApplyAll(d, ops, scoped())
	if err != nil {
		panic(err)
	}
	return out
}

func withEdge(t *testing.T) draft.Doc {
	return mustApply(t, base(t), op("transition.upsert", m{"id": id(20), "from_status_id": id(1), "to_status_id": id(2)}))
}

func TestGatesWithSameTypeAndPositionButOtherConfigStayDistinct(t *testing.T) {
	d := gateOps(withEdge(t),
		op("gate.upsert", m{"transition_id": id(20), "gate_type": "comment_required", "config": m{"min_length": 5}, "position": 1}),
		op("gate.upsert", m{"transition_id": id(20), "gate_type": "comment_required", "config": m{"min_length": 9}, "position": 1}))
	if n := len(d.Transitions[0].Gates); n != 2 {
		t.Fatalf("gates: %d", n)
	}
}

func TestGatesWithSameConfigButOtherFilterStayDistinct(t *testing.T) {
	d := gateOps(withEdge(t),
		op("gate.upsert", m{"transition_id": id(20), "gate_type": "comment_required", "config": m{"min_length": 5}, "when_filter": m{"a": 1}}),
		op("gate.upsert", m{"transition_id": id(20), "gate_type": "comment_required", "config": m{"min_length": 5}, "when_filter": m{"a": 2}}))
	if n := len(d.Transitions[0].Gates); n != 2 {
		t.Fatalf("gates: %d", n)
	}
}

func TestIdenticalNoIDOpsInOneBatchStayDistinctAndReplayConverges(t *testing.T) {
	g := op("gate.upsert", m{"transition_id": id(20), "gate_type": "comment_required", "config": m{"min_length": 5}})
	batch := []draft.Op{g, g}
	once := gateOps(withEdge(t), batch...)
	if len(once.Transitions[0].Gates) != 2 {
		t.Fatal("two op indexes are two gates")
	}
	twice := gateOps(once, batch...)
	if !reflect.DeepEqual(once, twice) {
		t.Fatal("replay of the same batch must converge")
	}
}

func TestDifferentBatchLayoutCreatesSecondGate(t *testing.T) {
	g := op("gate.upsert", m{"transition_id": id(20), "gate_type": "comment_required", "config": m{"min_length": 5}})
	once := gateOps(withEdge(t), g)
	other := gateOps(once, op("status.update", m{"id": id(2), "color": "#010203"}), g)
	if len(other.Transitions[0].Gates) != 2 {
		t.Fatal("documented limit: another layout needs a client id for idempotency")
	}
	withID := op("gate.upsert", m{"id": id(30), "transition_id": id(20), "gate_type": "comment_required", "config": m{"min_length": 5}})
	a := gateOps(withEdge(t), withID)
	b := gateOps(a, op("status.update", m{"id": id(2), "color": "#010203"}), withID)
	if len(b.Transitions[0].Gates) != 1 {
		t.Fatal("a client id converges across layouts")
	}
}

func TestLargeIntegerConfigsStayDistinct(t *testing.T) {
	mk := func(n string) draft.Op {
		return draft.Op{Op: "gate.upsert", Args: []byte(`{"transition_id":"` + id(20).String() + `","gate_type":"comment_required","config":{"min_length":` + n + `}}`)}
	}
	d := gateOps(withEdge(t), mk("9007199254740992"))
	d = gateOps(d, mk("9007199254740993"))
	if len(d.Transitions[0].Gates) != 2 {
		t.Fatal("2^53 and 2^53+1 are different configs")
	}
}

func TestLexicalNumberFormsGiveDistinctGates(t *testing.T) {
	mk := func(n string) draft.Op {
		return draft.Op{Op: "gate.upsert", Args: []byte(`{"transition_id":"` + id(20).String() + `","gate_type":"comment_required","config":{"min_length":` + n + `}}`)}
	}
	d := withEdge(t)
	for _, n := range []string{"100", "1e2", "100"} {
		d = gateOps(d, mk(n))
	}
	if len(d.Transitions[0].Gates) != 2 {
		t.Fatalf("100 and 1e2 are two keys, the repeated 100 converges: %d", len(d.Transitions[0].Gates))
	}
}
