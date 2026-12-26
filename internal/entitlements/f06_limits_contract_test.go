package entitlements_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/manish96170/draqen-api/internal/entitlements"
)

var xEntitlement = regexp.MustCompile(`(?m)^\s+x-entitlement:\s*(\S+)\s*$`)

// No F06 operation carries an x-entitlement mark for a key that is true on every plan: such a mark could only ever answer 402 on a plan
// the seed already grants, and the doc says Free has no caps on workflows, gates or custom fields.
func TestF06ContractHasNoAlwaysTrueEntitlementMarks(t *testing.T) {
	var files []string
	for _, pat := range []string{"workflow*.yaml", "fields*.yaml"} {
		m, _ := filepath.Glob("../../contract/" + pat)
		files = append(files, m...)
	}
	if len(files) < 4 {
		t.Fatalf("found %d F06 contract fragments, want at least 4", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range xEntitlement.FindAllStringSubmatch(string(b), -1) {
			if slices.Contains(entitlements.F06AlwaysTrueKeys, m[1]) {
				t.Errorf("%s: x-entitlement %s is true on every plan, drop the mark", filepath.Base(f), m[1])
			}
		}
	}
}
