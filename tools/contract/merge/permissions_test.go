package merge

import (
	"reflect"
	"testing"
)

func TestPermissionsReadsOnlyCanonicalName(t *testing.T) {
	got := permissions(map[string]any{"x-permissions": []any{"a.read", "b.read"}})
	if !reflect.DeepEqual(got, []string{"a.read", "b.read"}) {
		t.Errorf("x-permissions: %v", got)
	}
	if got := permissions(map[string]any{"x-permission": "a.read"}); len(got) != 0 {
		t.Errorf("x-permission alias must be ignored after F00-U74: %v", got)
	}
}
