package draft_test

import (
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

func TestACLSet(t *testing.T) {
	d := base(t)
	d = mustApply(t, d, op("transition.upsert", m{"id": id(20), "from_status_id": id(1), "to_status_id": id(2)}))
	role, grp := id(60), id(61)
	args := m{"transition_id": id(20), "access_mode": "restricted", "entries": []m{
		{"subject_type": "role", "role_id": role, "effect": "allow"},
		{"subject_type": "group", "group_id": grp, "effect": "deny"},
		{"subject_type": "member_type", "member_type": "customer", "effect": "deny"},
		{"subject_type": "role", "role_id": role, "effect": "allow"}}}
	d = mustApply(t, d, op("acl.set", args))
	tr := d.Transitions[0]
	if tr.AccessMode != "restricted" || len(tr.ACL) != 3 {
		t.Fatalf("%+v", tr)
	}
	same := mustApply(t, d, op("acl.set", args))
	if !reflect.DeepEqual(d, same) {
		t.Fatal("acl.set is not idempotent")
	}
	bad := func(entries any, mode string, want string) {
		wantCode(t, d, op("acl.set", m{"transition_id": id(20), "access_mode": mode, "entries": entries}), want)
	}
	bad([]m{{"subject_type": "role", "role_id": role, "group_id": grp, "effect": "allow"}}, "restricted", draft.CodeArgsInvalid)
	bad([]m{{"subject_type": "role", "effect": "allow"}}, "restricted", draft.CodeArgsInvalid)
	bad([]m{{"subject_type": "member_type", "member_type": "alien", "effect": "allow"}}, "restricted", draft.CodeArgsInvalid)
	bad([]m{{"subject_type": "role", "role_id": role, "effect": "maybe"}}, "restricted", draft.CodeArgsInvalid)
	bad([]m{{"subject_type": "bogus", "effect": "allow"}}, "restricted", draft.CodeArgsInvalid)
	bad([]m{{"subject_type": "role", "role_id": role, "effect": "allow"}, {"subject_type": "role", "role_id": role, "effect": "deny"}}, "restricted", draft.CodeArgsInvalid)
	bad([]m{{"subject_type": "role", "role_id": role, "effect": "allow"}}, "everyone", draft.CodeArgsInvalid)
	bad([]m{}, "nope", draft.CodeArgsInvalid)
	wantCode(t, d, op("acl.set", m{"transition_id": id(99), "access_mode": "everyone", "entries": []m{}}), draft.CodeTransitionNotFound)
	d = mustApply(t, d, op("acl.set", m{"transition_id": id(20), "access_mode": "everyone", "entries": []m{}}))
	if len(d.Transitions[0].ACL) != 0 {
		t.Fatal("everyone clears")
	}
}

func TestGateUpsertRemove(t *testing.T) {
	d := base(t)
	d = mustApply(t, d, op("transition.upsert", m{"id": id(20), "from_status_id": id(1), "to_status_id": id(2)}))
	d = mustApply(t, d, op("transition.upsert", m{"id": id(21), "from_status_id": id(2), "to_status_id": id(3)}))
	g := m{"id": id(30), "transition_id": id(20), "gate_type": "comment_required", "config": m{"min_length": 5}, "message_i18n": m{"en": "Comment"}}
	d = mustApply(t, d, op("gate.upsert", g))
	again := mustApply(t, d, op("gate.upsert", g))
	if !reflect.DeepEqual(d, again) {
		t.Fatal("gate.upsert is not idempotent")
	}
	d = mustApply(t, d, op("gate.upsert", m{"transition_id": id(20), "gate_type": "required_fields", "config": m{"fields": []m{{"field": "builtin:resolution"}}}}))
	gs := d.Transitions[0].Gates
	if len(gs) != 2 || gs[0].Position != 0 || gs[1].Position != 1 || !gs[1].IsEnabled || gs[0].ConfigSchemaVersion != 1 {
		t.Fatalf("%+v", gs)
	}
	d = mustApply(t, d, op("gate.upsert", m{"id": id(30), "transition_id": id(20), "gate_type": "comment_required", "config": m{}, "is_enabled": false, "position": 9}))
	if g0 := d.Transitions[0].Gates[1]; g0.ID != id(30) || g0.IsEnabled || g0.Position != 9 {
		t.Fatalf("update: %+v", d.Transitions[0].Gates)
	}
	wantCode(t, d, op("gate.upsert", m{"id": id(30), "transition_id": id(21), "gate_type": "comment_required", "config": m{}}), draft.CodeIDInUse)
	wantCode(t, d, op("gate.upsert", m{"transition_id": id(99), "gate_type": "x", "config": m{}}), draft.CodeTransitionNotFound)
	wantCode(t, d, op("gate.upsert", m{"transition_id": id(20), "gate_type": "x", "config": []int{1}}), draft.CodeArgsInvalid)
	wantCode(t, d, op("gate.upsert", m{"transition_id": id(20), "config": m{}}), draft.CodeArgsInvalid)
	d = mustApply(t, d, op("gate.remove", m{"id": id(30)}))
	d = mustApply(t, d, op("gate.remove", m{"id": id(30)}))
	if len(d.Transitions[0].Gates) != 1 {
		t.Fatal("remove")
	}
	e := draft.Env{GateSchema: func(string) int { return 3 }}
	out, _ := draft.Apply(d, op("gate.upsert", m{"transition_id": id(20), "gate_type": "pr_merged", "config": m{}}), e)
	if out.Transitions[0].Gates[1].ConfigSchemaVersion != 3 {
		t.Fatal("schema version from env")
	}
	_ = uuid.Nil
}

func TestMetaSLAAndUnknown(t *testing.T) {
	d := base(t)
	d = mustApply(t, d, op("workflow.update_meta", m{"name_i18n": m{"en": "Support"}, "description_i18n": m{"en": "d"}}))
	if d.Workflow.NameI18n["en"] != "Support" || d.Workflow.DescriptionI18n["en"] != "d" {
		t.Fatal("meta")
	}
	wantCode(t, d, op("workflow.update_meta", m{"name_i18n": m{"en": ""}}), draft.CodeArgsInvalid)
	d = mustApply(t, d, op("status.set_sla_pause", m{"id": id(2), "enabled": true, "applies_to": "resolution", "reason_key": "waiting_on_customer"}))
	d = mustApply(t, d, op("status.set_sla_pause", m{"id": id(2), "enabled": true}))
	if len(d.SLAPauseIDs) != 1 {
		t.Fatal("pause is a set")
	}
	wantCode(t, d, op("status.set_sla_pause", m{"id": id(2), "enabled": true, "applies_to": "all"}), draft.CodeArgsInvalid)
	wantCode(t, d, op("status.set_sla_pause", m{"id": id(2)}), draft.CodeArgsInvalid)
	wantCode(t, d, op("status.set_sla_pause", m{"id": id(99), "enabled": true}), draft.CodeStatusNotFound)
	d = mustApply(t, d, op("status.set_sla_pause", m{"id": id(2), "enabled": false}))
	if len(d.SLAPauseIDs) != 0 {
		t.Fatal("unset")
	}
	wantCode(t, d, op("status.bogus", m{}), draft.CodeOpUnknown)
}

func TestApplyAllIndexAndRoundTrip(t *testing.T) {
	d := base(t)
	_, err := draft.ApplyAll(d, []draft.Op{op("status.update", m{"id": id(2)}), op("status.remove", m{"id": id(1)})}, env())
	var ie *draft.IndexedError
	if !asIndexed(err, &ie) || ie.Index != 1 {
		t.Fatalf("%v", err)
	}
	raw, err := draft.Encode(d)
	if err != nil {
		t.Fatal(err)
	}
	back, err := draft.Decode(raw)
	if err != nil || !reflect.DeepEqual(back, d) {
		t.Fatalf("round trip: %v", err)
	}
	if _, err := draft.Decode([]byte(`{"v":2}`)); err == nil {
		t.Fatal("version")
	}
}

func asIndexed(err error, out **draft.IndexedError) bool {
	ie, ok := err.(*draft.IndexedError)
	*out = ie
	return ok
}
