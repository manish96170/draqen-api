package merge

import (
	"bytes"
	"strings"
	"testing"
)

// The fragments committed in contract/ merge, twice with the same bytes, and the foundation operations are listed.
func TestRepositoryContractMerges(t *testing.T) {
	first, err := Render("../../../contract")
	if err != nil {
		t.Fatal(err)
	}
	second, err := Render("../../../contract")
	if err != nil {
		t.Fatal(err)
	}
	for n, b := range first {
		if !bytes.Equal(b, second[n]) {
			t.Fatalf("%s is not deterministic", n)
		}
	}
	for _, id := range []string{"getHealth", "getVersion"} {
		if !strings.Contains(string(first[FileOperations]), id) {
			t.Fatalf("operations.json lacks %s", id)
		}
	}
	if !strings.Contains(string(first[FilePublicYAML]), "getHealth") {
		t.Fatal("public file lacks getHealth")
	}
}
