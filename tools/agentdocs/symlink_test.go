package agentdocs

import (
	"os"
	"path/filepath"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

func TestAgentsMdIsASymlinkToClaudeMd(t *testing.T) {
	root := repoRoot(t)
	if _, err := os.Stat(filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatalf("CLAUDE.md missing: %v", err)
	}
	fi, err := os.Lstat(filepath.Join(root, "AGENTS.md"))
	if err != nil {
		t.Fatalf("AGENTS.md missing: %v", err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("AGENTS.md must be a symlink to CLAUDE.md (ln -s CLAUDE.md AGENTS.md), not a copy")
	}
	target, err := os.Readlink(filepath.Join(root, "AGENTS.md"))
	if err != nil || target != "CLAUDE.md" {
		t.Fatalf("AGENTS.md points to %q (%v), want CLAUDE.md", target, err)
	}
}
