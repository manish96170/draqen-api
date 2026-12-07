package merge

import (
	"reflect"
	"strings"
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

func TestCatalogueCarriesPaginatedAndFilter(t *testing.T) {
	out, err := render(t, map[string]string{"m.yaml": "openapi: 3.1.0\ninfo: {title: m, version: 0.0.0}\npaths:\n  /v1/a:\n    get:\n" + op("listA", "      x-draqen-paginated: true\n      x-draqen-filter: AFilter\n")})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"paginated": true`, `"filter": "AFilter"`} {
		if !strings.Contains(string(out[FileOperations]), want) {
			t.Errorf("operations.json lacks %s:\n%s", want, out[FileOperations])
		}
	}
}
