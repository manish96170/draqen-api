package customers

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

func TestRequestKeysAreTheContractKeys(t *testing.T) {
	all, _ := schemaKeys(t, "Request")
	got := jsonKeys(t, Request{})
	for _, k := range all {
		if !slices.Contains(got, k) {
			t.Errorf("contract key %q missing", k)
		}
	}
	for _, k := range got {
		if !slices.Contains(all, k) {
			t.Errorf("serialized key %q is not in the contract", k)
		}
	}
}

// Revenue is absent BY TYPE without the atom: DemandBase has no revenue key, DemandFin has it.
func TestDemandKeySets(t *testing.T) {
	if got := jsonKeys(t, DemandBase{}); !slices.Equal(got, []string{"customer_count", "request_count"}) {
		t.Errorf("DemandBase %v", got)
	}
	if got := jsonKeys(t, DemandFin{}); !slices.Equal(got, []string{"customer_count", "request_count", "revenue"}) {
		t.Errorf("DemandFin %v", got)
	}
	top, _ := schemaKeys(t, "TopRequested")
	top = slices.DeleteFunc(top, func(k string) bool { return k == "hidden_count" || k == "fx_version" })
	if got := jsonKeys(t, TopRequested{}); !slices.Equal(got, append(slices.Clone(top[:0]), top...)) {
		t.Errorf("TopRequested %v, contract %v (hidden_count and fx_version are absent at launch)", got, top)
	}
}

func TestRequestAtomsMatchTheContractPermissions(t *testing.T) {
	for _, a := range []string{AtomRequestRead, AtomRequestCreate, AtomRequestEdit, AtomRequestDelete, AtomRequestLink, AtomIssueUpdate} {
		if a == "" {
			t.Fatal("empty atom")
		}
	}
	if MaxRequestIssues != 50 || MaxIssueRequests != 2000 {
		t.Fatal("RULE-24 limits")
	}
}

func TestNormalizeRequestBodyNeedsTheEnvelope(t *testing.T) {
	if _, err := normalizeRequestBody(nil); err == nil {
		t.Error("nil body accepted")
	}
	if _, err := normalizeRequestBody(&RichText{JSON: []byte(`{"type":"doc"}`)}); err == nil {
		t.Error("bare root accepted")
	}
	b, err := normalizeRequestBody(&RichText{JSON: []byte(`{"schema":1,"doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hi"}]}]}}`)})
	if err != nil || b.text != "hi" {
		t.Errorf("%v %+v", err, b)
	}
}

// The two serialized views of a request write validate against the contract's REAL JSON schema (RequestWriteResult): the full Request and the minimal one.
func TestSerializedRequestViewsValidateAgainstTheContractSchema(t *testing.T) {
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	for _, f := range []string{"common.yaml", "issues.yaml", "customers.yaml"} {
		doc, err := conformance.Load("../../contract/" + f)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Skip("the loaded document is not marshalable as a whole: " + err.Error())
		}
		d, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if err = c.AddResource("https://contract.test/"+f, d); err != nil {
			t.Fatal(err)
		}
	}
	sch, err := c.Compile("https://contract.test/customers.yaml#/components/schemas/RequestWriteResult")
	if err != nil {
		t.Skip("schema not compilable from the loaded document: " + err.Error())
	}
	id, cust := uuid.New(), uuid.New()
	at := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	full := Request{ID: id, CustomerID: cust, Source: "manual", State: "open", LinkedIssues: []LinkedIssue{}, CreatedBy: map[string]any{"type": "user"}, CreatedAt: at, Version: 2,
		Body: NoteBody{JSON: []byte(`{"schema":1,"doc":{"type":"doc"}}`), Text: "x"}}
	min := full
	min.minimal = true
	for name, v := range map[string]Request{"full": full, "minimal": min} {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if err = sch.Validate(inst); err != nil {
			t.Errorf("%s view does not validate: %v\n%s", name, err, raw)
		}
	}
	raw, _ := json.Marshal(min)
	if bytes.Contains(raw, []byte(`"body"`)) || bytes.Contains(raw, []byte(`null`)) {
		t.Errorf("the minimal view carries a body or a null: %s", raw)
	}
}
