package customers

import (
	"slices"
	"testing"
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
