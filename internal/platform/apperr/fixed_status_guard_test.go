package apperr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixedStatusSetOnlyByConstructor(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("glob: %v", err)
	}
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if c := strings.Count(string(b), "fixedStatus = true"); c > 0 && f != "entitlement_blocked.go" || c > 1 {
			t.Errorf("%s sets fixedStatus %d times; only EntitlementBlocked may", f, c)
		} else {
			n += c
		}
	}
	if n != 1 {
		t.Fatalf("fixedStatus = true appears %d times, want exactly 1", n)
	}
}
