package segment

import (
	"os"
	"reflect"
	"sort"
	"testing"
)

func nonText(v any, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		if t := x["type"]; t != "text" && t != "paragraph" && t != "heading" && t != nil && x["content"] == nil {
			*out = append(*out, string(enc(x)))
		}
		for k, e := range x {
			if k != "marks" {
				nonText(e, out)
			}
		}
	case []any:
		for _, e := range x {
			nonText(e, out)
		}
	}
}

func atomsOf(t *testing.T, s string) []string {
	var out []string
	nonText(decode(t, s), &out)
	sort.Strings(out)
	return out
}

// FuzzRebuildValidate: whatever a provider returns, Validate and Rebuild never panic, and a text that passes
// validation rebuilds into a document that keeps every non-text node exactly once.
func FuzzRebuildValidate(f *testing.F) {
	f.Add(0, true, "")
	f.Add(1, false, "\u27e6p0\u27e7 \u27e6p1\u27e7")
	f.Add(1, true, `<x id="p0"/> <x id="p0"/>`)
	f.Add(2, false, "\u27e6r1\u27e7a\u27e6/r1\u27e7 \u27e6p0\u27e7 \u27e6p2\u27e7 \u27e6p3\u27e7")
	f.Add(2, true, `<r id="r1">x</r> <x id="p0"/> <x id="p2"/> <x id="p3"/>`)
	f.Add(3, false, "\u27e6/r1\u27e7\u27e6r1\u27e7 \u27e7 \u27e6 7 \u27e7 \u27e6p99999999999999999999\u27e7")
	f.Add(0, false, "שלום \u27e6p0\u27e7 日本語 \u27e6P1\u27e7")
	doc, err := os.ReadFile("testdata/lists.json")
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, idx int, xml bool, s string) {
		o := goldenOpt
		if xml {
			o.Mode = XML
		}
		ex := mustExtract(t, string(doc), o)
		i := ((idx % len(ex.Blocks)) + len(ex.Blocks)) % len(ex.Blocks)
		tr := sources(ex)
		tr[i] = s
		out, err := Rebuild(ex, tr)
		if (Validate(ex.Blocks[i], o.Mode, s) == nil) != (err == nil) {
			t.Fatalf("Validate and Rebuild disagree: %v", err)
		}
		if err == nil && !reflect.DeepEqual(atomsOf(t, string(out)), atomsOf(t, string(doc))) {
			t.Fatalf("non-text nodes changed for %q", s)
		}
	})
}

// FuzzExtractIdentity: any input either fails with a coded error or round-trips.
func FuzzExtractIdentity(f *testing.F) {
	for _, n := range []string{"tables", "lists", "tasks", "unicode"} {
		d, err := os.ReadFile("testdata/" + n + ".json")
		if err != nil {
			f.Fatal(err)
		}
		f.Add(d, false)
		f.Add(d, true)
	}
	f.Add([]byte(`{"type":"paragraph","content":[{"type":"text","text":"\u27e6p0\u27e7 &amp; <r id=\"r0\">"}]}`), true)
	f.Add([]byte(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"a","marks":[]},{"type":"text","text":"b"}]}]}`), false)
	f.Fuzz(func(t *testing.T, doc []byte, xml bool) {
		o := goldenOpt
		if xml {
			o.Mode = XML
		}
		ex, err := Extract(doc, o)
		if err != nil {
			if code(err) == "" {
				t.Fatalf("uncoded error %v", err)
			}
			return
		}
		out, err := Rebuild(ex, sources(ex))
		if err != nil {
			t.Fatalf("own source rejected: %v", err)
		}
		if _, err := Extract(out, o); err != nil {
			t.Fatalf("rebuilt document does not extract: %v", err)
		}
	})
}
