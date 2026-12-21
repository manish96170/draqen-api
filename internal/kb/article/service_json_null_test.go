package article

import (
	"encoding/json"
	"testing"
)

// The contract types `translations` and `tags` as arrays: an article with none must serialize `[]`, never `null`, in the staff view, the
// reader view and the 409 `extensions.current` (which uses the same marshaller).
func TestEmptyCollectionsSerializeAsArraysNotNull(t *testing.T) {
	for name, a := range map[string]Article{"staff": {}, "reader": {readerView: true}} {
		raw, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"translations", "tags"} {
			if string(m[k]) != "[]" {
				t.Fatalf("%s view: %s = %s, want []", name, k, m[k])
			}
		}
	}
}
