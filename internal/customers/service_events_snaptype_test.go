package customers

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// prose matches a free-text remark after a field (`}? (redacted unless ...)`), never an `enum(...)`, which has no space before its parenthesis.
var prose = regexp.MustCompile(`\s\([^)]*\)`)

// snapTypeSpec resolves a named snapshot type (`CustomerSnap: id, name, ...`, possibly continued on indented lines) from the catalogue source events.md.
func snapTypeSpec(t *testing.T, name string) map[string]*field {
	t.Helper()
	raw, err := os.ReadFile("../../catalogs-snapshot/events.md")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	for i, l := range lines {
		if !strings.HasPrefix(l, name+":") {
			continue
		}
		def := strings.TrimPrefix(l, name+":")
		for j := i + 1; j < len(lines) && strings.HasPrefix(lines[j], "  "); j++ {
			def += " " + strings.TrimSpace(lines[j])
		}
		return parseFields(prose.ReplaceAllString(def, ""))
	}
	t.Fatalf("%s is not defined in events.md", name)
	return nil
}

// The CustomerSnap TYPE is named by customer.created and customer.updated (`customer CustomerSnap`): its nested keys, domains included, are checked against
// the type definition. slug and status are the only extras (the web client and the sync consumer key by them); required keys are present and not null.
func TestCustomerSnapKeysMatchTheCatalogueType(t *testing.T) {
	want := snapTypeSpec(t, "CustomerSnap")
	if _, ok := want["domains"]; !ok || want["domains"].Optional {
		t.Fatal("the catalogue must define CustomerSnap.domains as required")
	}
	c := full()
	c.Domains = []string{"a.example.test"}
	for name, ev := range map[string]any{"customer.created": EventCustomerCreated(c, "api").Payload, "customer.updated": EventCustomerUpdated(c, []string{"name"}).Payload} {
		obj, ok := payloadMap(t, ev)["customer"].(map[string]any)
		if !ok {
			t.Fatalf("%s: no customer object", name)
		}
		checkObject(t, name+".customer", obj, want, []string{"slug", "status"}, false)
		if d, _ := obj["domains"].([]any); len(d) != 1 {
			t.Errorf("%s: domains %v", name, obj["domains"])
		}
	}
	empty := payloadMap(t, EventCustomerUpdated(full(), nil).Payload)["customer"].(map[string]any)
	if d, ok := empty["domains"].([]any); !ok || len(d) != 0 {
		t.Errorf("a customer without domains must carry [], got %v", empty["domains"])
	}
}
