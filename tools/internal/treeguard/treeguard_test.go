package treeguard

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiff(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "a.go"), nil, 0o644)
	before, err := Snapshot(root)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(root, "internal/gen/permcattmp1"), 0o755)
	_ = os.WriteFile(filepath.Join(root, ".git/x"), nil, 0o644)
	_ = os.Remove(filepath.Join(root, "a.go"))
	after, _ := Snapshot(root)
	got := Diff(before, after)
	want := []string{"+ internal", "+ internal/gen", "+ internal/gen/permcattmp1", "- a.go"}
	if len(got) != len(want) {
		t.Fatalf("got %q want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %q want %q", got, want)
		}
	}
}

func TestNestedOutputNamesAreTracked(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "internal/bin"), 0o755)
	snap, _ := Snapshot(root)
	if snap["bin"] != false || !snap["internal/bin"] {
		t.Fatalf("root bin must be skipped and nested bin tracked: %v", snap)
	}
}
