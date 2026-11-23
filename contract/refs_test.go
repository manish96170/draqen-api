package contract

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func load(t *testing.T, file string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return doc
}

func pointer(doc any, ptr string) (any, bool) {
	cur := doc
	for _, part := range strings.Split(strings.TrimPrefix(ptr, "#/"), "/") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[part]; !ok {
			return nil, false
		}
	}
	return cur, true
}

func collectRefs(v any, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, c := range x {
			if s, ok := c.(string); ok && k == "$ref" {
				*out = append(*out, s)
			}
			collectRefs(c, out)
		}
	case []any:
		for _, c := range x {
			collectRefs(c, out)
		}
	}
}

func files(t *testing.T) []string {
	t.Helper()
	fs, err := filepath.Glob("*.yaml")
	if err != nil || len(fs) == 0 {
		t.Fatalf("no contract files: %v", err)
	}
	return fs
}

// resolve follows a $ref written in file; a target in another file resolves against that file.
func resolve(t *testing.T, cache map[string]map[string]any, file, ref string) bool {
	name, ptr, _ := strings.Cut(ref, "#")
	if name == "" {
		name = file
	}
	if _, err := os.Stat(name); err != nil {
		return false
	}
	if cache[name] == nil {
		cache[name] = load(t, name)
	}
	_, ok := pointer(cache[name], "#"+ptr)
	return ok
}

func TestEveryRefResolves(t *testing.T) {
	cache := map[string]map[string]any{}
	n := 0
	for _, f := range files(t) {
		var refs []string
		collectRefs(load(t, f), &refs)
		for _, r := range refs {
			n++
			if !resolve(t, cache, f, r) {
				t.Errorf("%s: dangling $ref %s", f, r)
			}
		}
	}
	t.Logf("%d refs checked", n)
}

// wantComponents is the unit card list. Last and Before are deliberately absent (forward-only pagination at launch).
var wantComponents = map[string][]string{
	"parameters": {"First", "After", "OrderBy", "Filter", "Include", "Fields", "IdempotencyKey", "WorkspaceHeader"},
	"schemas":    {"Id", "Problem", "FieldError", "PageInfo", "GateFailed", "MutationResult"},
	"responses":  {"Unauthorized", "Forbidden", "NotFound", "Conflict", "RateLimited", "GateFailed", "ValidationFailed", "EntitlementRequired"},
	"headers":    {"Draqen-Sync-Id", "X-Request-Id", "Retry-After", "X-RateLimit-Requests-Limit", "X-RateLimit-Complexity-Reset"},
}

func TestCommonComponentsAndEveryFragmentCanRefThem(t *testing.T) {
	common := load(t, "common.yaml")
	cache := map[string]map[string]any{"common.yaml": common}
	for kind, names := range wantComponents {
		for _, n := range names {
			ref := "common.yaml#/components/" + kind + "/" + n
			if !resolve(t, cache, "x.yaml", ref) {
				t.Errorf("missing %s", ref)
			}
		}
	}
	for _, absent := range []string{"Last", "Before"} {
		if _, ok := pointer(common, "#/components/parameters/"+absent); ok {
			t.Errorf("parameter %s must not exist: pagination is forward only at launch", absent)
		}
	}
}

func TestBaseHoldsInfoServersBearerAuth(t *testing.T) {
	base := load(t, "_base.yaml")
	for _, p := range []string{"#/info/title", "#/info/version", "#/servers", "#/components/securitySchemes/bearerAuth/scheme"} {
		if _, ok := pointer(base, p); !ok {
			t.Errorf("_base.yaml lacks %s", p)
		}
	}
}
