package definition

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/manish96170/draqen-api/internal/rules"
)

func accepted(t *testing.T, raw string) []byte {
	t.Helper()
	d, err := Decode([]byte(raw))
	if err != nil {
		t.Fatalf("contract-valid document refused: %v\n%s", err, raw)
	}
	enc, err := Encode(d)
	if err != nil {
		t.Fatalf("encode: %v\n%s", err, raw)
	}
	c, _ := Canonical([]byte(raw))
	h1, _ := Hash([]byte(raw))
	h2, err := HashOf(d)
	if err != nil || !bytes.Equal(enc, c) || h1 != h2 {
		t.Fatalf("round trip or hash paths differ for %s: %v", raw, err)
	}
	return enc
}

func TestEmptyOptionalsAreKeptNotRefused(t *testing.T) {
	base := head + `[{"id":"a","kind":"if"}]}`
	h0, _ := Hash([]byte(base))
	for name, raw := range map[string]string{
		"then []":     head + `[{"id":"a","kind":"if","then":[]}]}`,
		"else []":     head + `[{"id":"a","kind":"if","else":[]}]}`,
		"label empty": head + `[{"id":"a","kind":"if","label":""}]}`,
		"type empty":  head + `[{"id":"a","kind":"action","type":""}]}`,
		"cron empty":  `{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"cron","cron":""}},"steps":[]}`,
	} {
		accepted(t, raw)
		if h, _ := Hash([]byte(raw)); h == h0 && name != "type empty" && name != "cron empty" {
			t.Errorf("%s: presence of an empty value must change the hash", name)
		}
	}
}

func TestUnknownPropertiesAreKept(t *testing.T) {
	a := accepted(t, `{"v":1,"trigger":{"type":"issue_created"},"steps":[],"future":123}`)
	b := accepted(t, `{"v":1,"trigger":{"type":"issue_created"},"steps":[],"future":456}`)
	if bytes.Equal(a, b) || !bytes.Contains(a, []byte(`"future":123`)) {
		t.Fatalf("unknown property lost: %s", a)
	}
	for _, raw := range []string{
		`{"v":1,"trigger":{"type":"issue_created","x":{"y":[1]}},"steps":[]}`,
		head + `[{"id":"a","kind":"delay","future":true}]}`,
		`{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"cron","x":1,"relative":{"x":null}}},"steps":[]}`,
	} {
		accepted(t, raw)
	}
}

func TestCaseVariantsAreDistinctProperties(t *testing.T) {
	d1, err1 := Decode([]byte(head + `[{"id":"a","kind":"condition","Kind":"action"}]}`))
	d2, err2 := Decode([]byte(head + `[{"id":"a","kind":"action","Kind":"condition"}]}`))
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if d1.Steps[0].Kind != "condition" || d2.Steps[0].Kind != "action" {
		t.Fatalf("exact name must drive the model: %v %v", d1.Steps[0].Kind, d2.Steps[0].Kind)
	}
	h1, _ := HashOf(d1)
	h2, _ := HashOf(d2)
	if h1 == h2 || reflect.DeepEqual(d1, d2) {
		t.Fatal("different documents must differ")
	}
	d3, err := Decode([]byte(head + `[{"id":"a","kind":"if","Then":[{"id":"BAD","kind":"zzz"}]}]}`))
	if err != nil || len(d3.Steps[0].Then) != 0 || d3.Steps[0].Extra["Then"] == nil {
		t.Fatalf("an aliased Then is an opaque extra, never a child node: %v", err)
	}
}

func TestSchemaAndModelAgree(t *testing.T) {
	sch, err := schema()
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		`{"v":1.0,"trigger":{"type":"issue_created"},"steps":[]}`,
		`{"v":1e0,"trigger":{"type":"issue_created"},"steps":[]}`,
		`{"v":10e-1,"trigger":{"type":"issue_created"},"steps":[]}`,
		`{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"interval","interval_s":3e2}},"steps":[]}`,
		`{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"interval","interval_s":300.0}},"steps":[]}`,
		`{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"interval","interval_s":9223372036854775808}},"steps":[]}`,
	} {
		inst, _ := jsonschema.UnmarshalJSON(bytes.NewReader([]byte(raw)))
		if err := sch.Validate(inst); err != nil {
			t.Fatalf("premise: schema must accept %s", raw)
		}
		d := mustDecode(t, raw)
		if d.V != 1 {
			t.Fatalf("v read as %d", d.V)
		}
		accepted(t, raw)
	}
	d := mustDecode(t, `{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"interval","interval_s":3e2}},"steps":[]}`)
	if d.Trigger.Schedule.IntervalS != 300 {
		t.Fatalf("interval read as %d", d.Trigger.Schedule.IntervalS)
	}
	big := mustDecode(t, `{"v":1,"trigger":{"type":"schedule","schedule":{"kind":"interval","interval_s":9223372036854775808}},"steps":[]}`)
	if got := string(big.Trigger.Schedule.Extra["interval_s"]); got != "9223372036854775808" || big.Trigger.Schedule.IntervalS != 0 {
		t.Fatalf("out-of-range integer must stay in Extra, got %q / %d", got, big.Trigger.Schedule.IntervalS)
	}
}

func mustDecode(t *testing.T, raw string) rules.Definition {
	t.Helper()
	d, err := Decode([]byte(raw))
	if err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	return d
}

func TestSpecExamplesAreAccepted(t *testing.T) {
	files, _ := filepath.Glob("testdata/spec/*.json")
	if len(files) < 2 {
		t.Fatalf("want the definition examples of data-model 06, got %d", len(files))
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		accepted(t, string(raw))
	}
}
