package kb_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
)

func TestSlugPreconditionsFailClosed(t *testing.T) {
	never := func(string) bool { return false }
	for _, bad := range []string{"", "-", "A", "a--b", "a b", "a/b", strings.Repeat("a", 81)} {
		if g, ok := kb.NextFreeSlug(bad, never, 0); ok || g != "" {
			t.Errorf("NextFreeSlug(%q) = %q %v", bad, g, ok)
		}
		if g, ok := kb.WithSuffix(bad, 2); ok || g != "" {
			t.Errorf("WithSuffix(%q) = %q %v", bad, g, ok)
		}
	}
	for _, bad := range []string{"", "/", "a/", "/a", "a//b", "a/B", "a/b/c/d", "a b/c"} {
		if g, ok := kb.NextFreePath(bad, never, 0); ok || g != "" {
			t.Errorf("NextFreePath(%q) = %q %v", bad, g, ok)
		}
		if g, ok := kb.WithPathSuffix(bad, 2); ok || g != "" {
			t.Errorf("WithPathSuffix(%q) = %q %v", bad, g, ok)
		}
		if kb.ValidPath(bad) {
			t.Errorf("ValidPath(%q)", bad)
		}
	}
	if !kb.ValidPath("a/b/c") || !kb.ValidPath("a") {
		t.Error("valid paths rejected")
	}
}

func TestSuffixKeepsCapAndPathDepth(t *testing.T) {
	full := strings.Repeat("a", kb.MaxSlugLen)
	got, ok := kb.NextFreeSlug(full, func(s string) bool { return s == full }, 0)
	if !ok || len(got) > kb.MaxSlugLen || !strings.HasSuffix(got, "-2") || !kb.ValidSlug(got) {
		t.Fatalf("capped suffix %q %v", got, ok)
	}
	p, ok := kb.NextFreePath("a/b/"+full, func(s string) bool { return s == "a/b/"+full }, 0)
	if !ok || !kb.ValidPath(p) || strings.Count(p, "/") != 2 {
		t.Fatalf("path suffix %q %v", p, ok)
	}
	if _, ok := kb.NextFreePath("a", func(string) bool { return true }, 3); ok {
		t.Fatal("probe limit")
	}
	if kb.Slugify("Привет") != kb.DefaultSlug {
		t.Fatal("non-Latin titles are dropped until the owner decides on transliteration")
	}
}
