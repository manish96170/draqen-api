package definition

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixtures(t *testing.T) map[string][]byte {
	t.Helper()
	files, err := filepath.Glob("testdata/fixtures/*.json")
	if err != nil || len(files) != 8 {
		t.Fatalf("want the 8 fixture definitions, got %d (%v)", len(files), err)
	}
	out := map[string][]byte{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(f)] = b
	}
	return out
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// def builds a minimal valid definition document around the given steps.
func def(t *testing.T, steps ...any) []byte {
	t.Helper()
	return mustJSON(t, map[string]any{"v": 1, "trigger": map[string]any{"type": "issue_created"}, "steps": steps})
}

func action(id string) map[string]any {
	return map[string]any{"id": id, "kind": "action", "type": "notify"}
}

// nestedIfs returns one top-level if whose chain of then-arrays holds n ifs, the innermost holding leaf (may be nil).
func nestedIfs(n int, leaf map[string]any) map[string]any {
	var node map[string]any
	for i := n; i >= 1; i-- {
		cur := map[string]any{"id": fmt.Sprintf("if%d", i), "kind": "if"}
		if node != nil {
			cur["then"] = []any{node}
		} else if leaf != nil {
			cur["then"] = []any{leaf}
		}
		node = cur
	}
	return node
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var de *Error
	if !errors.As(err, &de) {
		t.Fatalf("want *Error %s, got %v", code, err)
	}
	if de.Code != code {
		t.Fatalf("want code %s, got %s (%s)", code, de.Code, de.Detail)
	}
}

func repeat(s string, n int) string { return strings.Repeat(s, n) }
