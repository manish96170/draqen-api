package idempotency

import "testing"

func TestCanonicalJSONExport(t *testing.T) {
	got, ok := CanonicalJSON([]byte(`{"b": 1, "a": [true, null, 2.50]}`))
	if !ok || string(got) != `{"a":[true,null,2.5],"b":1}` {
		t.Errorf("got %s %v", got, ok)
	}
	if _, ok := CanonicalJSON([]byte(`{"a":1,"a":2}`)); ok {
		t.Error("duplicate member names have no canonical form")
	}
}
