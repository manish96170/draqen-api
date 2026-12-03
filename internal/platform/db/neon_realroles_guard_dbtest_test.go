//go:build dbtest

package db_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The opt-in smoke stays OFF: the reviewed endpoint list has no id and no file in the repository carries a Neon connection string.
func TestNeonSmokeStaysOff(t *testing.T) {
	root := "../../.."
	allow, err := os.ReadFile(filepath.Join(root, "deploy/neon/spikes_endpoints.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(allow), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			t.Fatal("deploy/neon/spikes_endpoints.txt lists an endpoint: the owner enables the smoke by changing this test in the same review")
		}
	}
	hits, err := scanNeonConnStrings(root)
	if err != nil {
		t.Fatalf("scan incomplete: %v", err)
	}
	for _, h := range hits {
		t.Errorf("%s carries a Neon connection string", h)
	}
}
