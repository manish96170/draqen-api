package kb_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
)

func TestSlugify(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Hello, World!", "hello-world"},
		{"  Reset   your password  ", "reset-your-password"},
		{"Café Crème", "café-crème"}, // B85: letters keep their accents (native script), NFC
		{"Straße & Ölpreis", "straße-ölpreis"},
		{"a---b__c", "a-bc"},                        // B85: other characters are dropped (underscore), hyphens and spaces separate
		{"v2.0 release notes", "v20-release-notes"}, // B85: "." is dropped, not turned into a hyphen
		{"日本語", "日本語"},                              // B85: the native script is kept
		{"", kb.DefaultSlug},
		{"---", kb.DefaultSlug},
		{"Заметки 2024", "заметки-2024"},
	}
	for _, tc := range tests {
		if got := kb.Slugify(tc.in); got != tc.want {
			t.Errorf("Slugify(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSlugifyBoundsAndIdempotent(t *testing.T) {
	long := strings.Repeat("word ", 40)
	s := kb.Slugify(long)
	if len(s) > kb.MaxSlugLen || !kb.ValidSlug(s) || strings.HasSuffix(s, "-") {
		t.Fatalf("long slug %q", s)
	}
	if kb.Slugify(s) != s {
		t.Fatalf("not idempotent: %q", s)
	}
	if got := kb.Slugify(strings.Repeat("x", 200)); len(got) != kb.MaxSlugLen {
		t.Fatalf("unbroken run length %d", len(got))
	}
}

func TestValidSlug(t *testing.T) {
	for s, want := range map[string]bool{"a": true, "a-b-1": true, "": false, "-a": false, "a-": false, "a--b": false, "A": false, "a_b": false,
		strings.Repeat("a", 81): false, strings.Repeat("a", 80): true} {
		if kb.ValidSlug(s) != want {
			t.Errorf("ValidSlug(%q) != %v", s, want)
		}
	}
}

func TestReservedCategorySlugs(t *testing.T) {
	for _, w := range kb.ReservedCategorySlugs {
		if !kb.IsReservedCategorySlug(w, 1) || !kb.IsReservedCategorySlug(strings.ToUpper(w), 1) {
			t.Errorf("%q must be reserved at depth 1", w)
		}
		if kb.IsReservedCategorySlug(w, 2) {
			t.Errorf("%q is allowed below depth 1", w)
		}
	}
	if len(kb.ReservedCategorySlugs) != 9 || kb.IsReservedCategorySlug("billing", 1) {
		t.Error("reserved list drifted from RULE-14")
	}
}

func TestNextFreeSlug(t *testing.T) {
	set := func(xs ...string) func(string) bool {
		return func(s string) bool {
			for _, x := range xs {
				if x == s {
					return true
				}
			}
			return false
		}
	}
	tests := []struct {
		name  string
		taken []string
		want  string
	}{
		{"free", nil, "guide"},
		{"first collision", []string{"guide"}, "guide-2"},
		{"second collision", []string{"guide", "guide-2"}, "guide-3"},
		{"gap is reused", []string{"guide", "guide-3"}, "guide-2"},
	}
	for _, tc := range tests {
		if got, ok := kb.NextFreeSlug("guide", set(tc.taken...), 0); !ok || got != tc.want {
			t.Errorf("%s: got %q %v, want %q", tc.name, got, ok, tc.want)
		}
	}
	if _, ok := kb.NextFreeSlug("guide", func(string) bool { return true }, 5); ok {
		t.Error("must give up after the probe limit")
	}
}

func TestWithSuffixKeepsLength(t *testing.T) {
	base := kb.Slugify(strings.Repeat("abcdefghi ", 20))
	for _, n := range []int{2, 9, 10, 1234} {
		got, ok := kb.WithSuffix(base, n)
		if !ok || len(got) > kb.MaxSlugLen || !kb.ValidSlug(got) || !strings.HasSuffix(got, "-"+strconv.Itoa(n)) {
			t.Errorf("WithSuffix(%d) = %q", n, got)
		}
	}
	if g, _ := kb.WithSuffix("a", 1); g != "a" {
		t.Error("n < 2 must not add a suffix")
	}
}

func TestNextFreePathSuffixesLastSegment(t *testing.T) {
	taken := map[string]bool{"billing/invoices": true, "billing/invoices-2": true}
	got, ok := kb.NextFreePath("billing/invoices", func(p string) bool { return taken[p] }, 0)
	if !ok || got != "billing/invoices-3" {
		t.Fatalf("got %q %v", got, ok)
	}
	if got, _ := kb.NextFreePath("top", func(p string) bool { return p == "top" }, 0); got != "top-2" {
		t.Fatalf("single segment: %q", got)
	}
	if g, _ := kb.WithPathSuffix("a/b", 1); g != "a/b" {
		t.Fatal("n < 2 must not add a suffix")
	}
}

func TestSearchConfigFor(t *testing.T) {
	for in, want := range map[string]string{"en": "english", "en-GB": "english", "es": "spanish", "es_MX": "spanish", "fr": "french", "de": "german",
		"it": "italian", "pt": "portuguese", "pt-BR": "portuguese", "nl": "dutch", "sv": "swedish", "ru": "russian", "ja": "simple", "zh-Hans": "simple", "": "simple"} {
		if got := kb.SearchConfigFor(in); got != want {
			t.Errorf("SearchConfigFor(%q) = %q, want %q", in, got, want)
		}
	}
}
