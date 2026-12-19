package cycles_test

import (
	"slices"
	"testing"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/gen"
)

// The policy reads the keys with the types and scopes the generated registry declares; a drift on either side fails here.
func TestPolicyKeysMatchTheGeneratedRegistry(t *testing.T) {
	want := map[string]struct {
		typ    string
		scopes []string
	}{
		string(cycles.KeyEnabled):      {"bool", []string{"team", "workspace"}},
		string(cycles.KeyCooldownDays): {"int", []string{"team", "workspace"}},
		string(cycles.KeyTimezone):     {"string", []string{"team"}},
	}
	for _, r := range gen.RegistrySettings {
		if w, ok := want[r.Key]; ok {
			if r.ValueType != w.typ || !slices.Equal(r.Scopes, w.scopes) {
				t.Errorf("%s: %s %v, policy expects %s %v", r.Key, r.ValueType, r.Scopes, w.typ, w.scopes)
			}
			delete(want, r.Key)
		}
	}
	if len(want) != 0 {
		t.Fatalf("keys missing from the registry: %v", want)
	}
}
