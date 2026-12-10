package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const catalogueFile = "../../../catalogs-snapshot/permissions.merged.yaml"

func loadContract(t *testing.T) []Entry {
	t.Helper()
	files, _ := filepath.Glob("../../../contract/*.yaml")
	p := &Problems{}
	es := LoadWithDesigned(files, "/v1", p)
	if bad := filterKnown(p.Errors); len(bad) > 0 {
		t.Fatalf("contract does not load: %v", bad)
	}
	return es
}

func TestContractAtomsAndEntitlementsExistInCatalogue(t *testing.T) {
	cat, err := os.ReadFile(catalogueFile)
	if err != nil {
		t.Fatal(err)
	}
	bad, err := checkCatalogue(loadContract(t), cat)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range dropKnown(bad, knownCatalogueFindings) {
		t.Error(m)
	}
}

func TestCatalogueCheckRejectsUnknownNames(t *testing.T) {
	cat, err := os.ReadFile(catalogueFile)
	if err != nil {
		t.Fatal(err)
	}
	es := loadContract(t)
	for i := range es {
		if len(es[i].Route.Permissions) > 0 && es[i].Route.Permissions[0] != "none" {
			es[i].Route.Permissions = append(es[i].Route.Permissions, "issue.no_such_atom")
			es[i].Route.Entitlement = "no_such_entitlement"
			break
		}
	}
	bad, err := checkCatalogue(es, cat)
	if err != nil {
		t.Fatal(err)
	}
	if !hasMsg(bad, `"issue.no_such_atom"`) || !hasMsg(bad, `"no_such_entitlement"`) {
		t.Errorf("mutation not caught: %v", bad)
	}
}

// firstAtomOnly lists operations whose x-permissions holds only the first atom; the other atoms are
// conditional (a body or query value) or dynamic and sit in a comment on the x-permissions line.
// TODO: the conditional-permission convention (for example an x-permissions-conditional extension) is an
// open owner decision (PASTE-LOG/issues.md); this list records the current state and decides nothing.
var firstAtomOnly = map[string]bool{
	"undoChange": true, "updateIssue": true, "deleteIssue": true, "moveIssue": true,
	"markIssueDuplicate": true, "cloneIssue": true, "createTemplate": true, "updateLabel": true,
	"reorderIssues": true, "putViewMeDisplay": true, "deleteViewMeDisplay": true,
}

func TestFirstAtomOnlyOperationsAreListed(t *testing.T) {
	files, _ := filepath.Glob("../../../contract/*.yaml")
	re := regexp.MustCompile(`^\s*x-permissions: \[[^\]]*\]\s*#`)
	opRe := regexp.MustCompile(`operationId:\s*(\w+)`)
	seen := map[string]bool{}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		op := ""
		for _, line := range strings.Split(string(b), "\n") {
			if m := opRe.FindStringSubmatch(line); m != nil {
				op = m[1]
			}
			if re.MatchString(line) {
				seen[op] = true
				if !firstAtomOnly[op] {
					t.Errorf("%s has extra permission atoms in a comment: add it to firstAtomOnly (TODO convention)", op)
				}
			}
		}
	}
	for op := range firstAtomOnly {
		if !seen[op] {
			t.Errorf("firstAtomOnly lists %s, which no longer has a commented x-permissions", op)
		}
	}
}
