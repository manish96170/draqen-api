package definition

import (
	"bytes"
	"reflect"
	"testing"
)

func TestRoundTripFixtures(t *testing.T) {
	for name, raw := range fixtures(t) {
		d, err := Decode(raw)
		if err != nil {
			t.Fatalf("%s: decode: %v", name, err)
		}
		enc, err := Encode(d)
		if err != nil {
			t.Fatalf("%s: encode: %v", name, err)
		}
		want, _ := Canonical(raw)
		got, err := Canonical(enc)
		if err != nil || !bytes.Equal(want, got) {
			t.Fatalf("%s: round trip changed the document\nwant %s\ngot  %s (%v)", name, want, got, err)
		}
		again, err := Decode(enc)
		if err != nil || !reflect.DeepEqual(d, again) {
			t.Fatalf("%s: decode(encode(d)) differs: %v", name, err)
		}
	}
}

func TestEncodeRefusesInvalid(t *testing.T) {
	d, err := Decode(def(t, action("a")))
	if err != nil {
		t.Fatal(err)
	}
	d.V = 2
	if _, err := Encode(d); err == nil {
		t.Fatal("Encode must validate before it emits")
	}
}

func TestSchemaRejects(t *testing.T) {
	ok := func(m map[string]any) map[string]any { m["id"] = "a"; return m }
	cases := map[string][]byte{
		"empty":               nil,
		"not an object":       []byte(`[]`),
		"trailing data":       append(def(t, action("a")), []byte(` {}`)...),
		"truncated":           []byte(`{"v":1,"trigger":`),
		"missing v":           []byte(`{"trigger":{"type":"issue_created"},"steps":[]}`),
		"v is 2":              []byte(`{"v":2,"trigger":{"type":"issue_created"},"steps":[]}`),
		"v is a string":       []byte(`{"v":"1","trigger":{"type":"issue_created"},"steps":[]}`),
		"missing trigger":     []byte(`{"v":1,"steps":[]}`),
		"missing steps":       []byte(`{"v":1,"trigger":{"type":"issue_created"}}`),
		"unknown trigger":     []byte(`{"v":1,"trigger":{"type":"issue_deleted"},"steps":[]}`),
		"steps is an object":  []byte(`{"v":1,"trigger":{"type":"issue_created"},"steps":{}}`),
		"unknown node kind":   def(t, map[string]any{"id": "a", "kind": "loop"}),
		"node without kind":   def(t, map[string]any{"id": "a"}),
		"node without id":     def(t, map[string]any{"kind": "action"}),
		"id uppercase":        def(t, map[string]any{"id": "Abc", "kind": "action"}),
		"id starts with 1":    def(t, map[string]any{"id": "1a", "kind": "action"}),
		"id has a dash":       def(t, map[string]any{"id": "a-b", "kind": "action"}),
		"id with newline":     def(t, map[string]any{"id": "a\n", "kind": "action"}),
		"id is 33 chars":      def(t, map[string]any{"id": "a" + repeat("b", 32), "kind": "action"}),
		"empty id":            def(t, map[string]any{"id": "", "kind": "action"}),
		"label is 121 chars":  def(t, ok(map[string]any{"kind": "condition", "label": repeat("x", 121)})),
		"on_false invalid":    def(t, ok(map[string]any{"kind": "condition", "on_false": "skip"})),
		"on_error invalid":    def(t, ok(map[string]any{"kind": "action", "on_error": "retry"})),
		"run_as invalid":      def(t, ok(map[string]any{"kind": "action", "run_as": "root"})),
		"recheck not bool":    def(t, ok(map[string]any{"kind": "delay", "recheck": "yes"})),
		"nested bad id":       def(t, ok(map[string]any{"kind": "if", "then": []any{map[string]any{"id": "X", "kind": "action"}}})),
		"interval is 299":     []byte(`{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"interval","interval_s":299}},"steps":[]}`),
		"schedule kind":       []byte(`{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"daily"}},"steps":[]}`),
		"relative at 30:00":   []byte(`{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"relative_to_field","relative":{"at":"30:00"}}},"steps":[]}`),
		"layout is an array":  []byte(`{"v":1,"trigger":{"type":"issue_created"},"steps":[],"layout":[]}`),
		"filters is an array": []byte(`{"v":1,"trigger":{"type":"issue_created","filters":[]},"steps":[]}`),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Decode(raw)
			wantCode(t, err, CodeInvalid)
		})
	}
}

func TestSchemaAccepts(t *testing.T) {
	cases := map[string][]byte{
		"empty steps":        []byte(`{"v":1,"trigger":{"type":"issue_created"},"steps":[]}`),
		"id of 32 chars":     def(t, map[string]any{"id": "a" + repeat("b", 31), "kind": "action"}),
		"id of 1 char":       def(t, map[string]any{"id": "a", "kind": "delay"}),
		"id with digits":     def(t, map[string]any{"id": "a_9", "kind": "delay"}),
		"label of 120 chars": def(t, map[string]any{"id": "a", "kind": "condition", "label": repeat("é", 120)}),
		"interval of 300":    []byte(`{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"interval","interval_s":300}},"steps":[]}`),
		"relative at 23:59":  []byte(`{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"relative_to_field","relative":{"at":"23:59"}}},"steps":[]}`),
		"layout null":        []byte(`{"v":1,"trigger":{"type":"issue_created"},"steps":[],"layout":null}`),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Decode(raw); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestEveryTriggerTypeDecodes(t *testing.T) {
	for _, tt := range []string{"issue_created", "issue_updated", "issue_status_changed", "issue_field_changed", "comment_added",
		"schedule", "sla_warning", "sla_breached", "git_pr_event", "incoming_webhook"} {
		raw := []byte(`{"v":1,"trigger":{"type":"` + tt + `"},"steps":[]}`)
		if _, err := Decode(raw); err != nil {
			t.Fatalf("%s: %v", tt, err)
		}
	}
}

func TestFixturesKeepModeledFields(t *testing.T) {
	d, err := Decode(fixtures(t)["notify_on_high_priority.json"])
	if err != nil || len(d.Layout) == 0 || d.Extra != nil || d.Steps[0].Extra != nil {
		t.Fatalf("layout must be a modeled field and nothing may fall into Extra: %v %v", err, d.Extra)
	}
}
