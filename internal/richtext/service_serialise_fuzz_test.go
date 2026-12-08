package richtext

import (
	"encoding/json"
	"strings"
	"testing"
)

// Seeds only in CI (golden documents, fixtures and the testdata/fuzz corpus); run `go test -fuzz FuzzSerialise` locally.
func FuzzSerialise(f *testing.F) {
	for _, d := range goldenDocs(f) {
		f.Add([]byte(d.Doc), true)
	}
	for _, fx := range loadFixtures(f) {
		if n, err := Normalize(fx.bytes(), Options{Profile: ProfileIssueField}); err == nil {
			f.Add([]byte(n.Canonical.Doc), false)
		}
	}
	f.Fuzz(func(t *testing.T, doc []byte, withResolver bool) {
		var r LinkResolver
		if withResolver {
			r = fakeResolver{}
		}
		d := Doc{Schema: 1, Doc: json.RawMessage(doc)}
		md, mdErr := toMarkdown(d, r)
		html, htmlErr := ToEmailHTML(d, r)
		if (mdErr == nil) != (htmlErr == nil) {
			t.Fatalf("serialisers disagree: %v / %v", mdErr, htmlErr)
		}
		if mdErr != nil {
			return
		}
		checkHTML(t, html)
		if len(md) > maxOutput+1 || len(html) > maxOutput {
			t.Fatal("output unbounded")
		}
		if md2, _ := toMarkdown(d, r); md2 != md {
			t.Fatal("markdown not deterministic")
		}
	})
}

// FuzzSerialiseText puts arbitrary text in a paragraph: the text can never become markup.
func FuzzSerialiseText(f *testing.F) {
	for _, w := range words {
		f.Add(w, "")
	}
	f.Add("x", "javascript:alert(1)")
	f.Add("x", "https://e.com/\"onmouseover=\"x")
	f.Fuzz(func(t *testing.T, text, href string) {
		nodes := []any{jtxt(strings.ToValidUTF8(text, "?"))}
		if href != "" {
			ln := jtxt("l")
			ln["marks"] = []any{map[string]any{"type": "link", "attrs": map[string]any{"href": href}}}
			nodes = append(nodes, ln)
		}
		b, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": nodes}}})
		d := Doc{Schema: 1, Doc: b}
		html, err := ToEmailHTML(d, nil)
		if err != nil {
			return
		}
		checkHTML(t, html)
		md, err := ToMarkdown(d)
		if err != nil {
			t.Fatalf("html ok, markdown failed: %v", err)
		}
		if hasRawLT(md) {
			t.Fatalf("unescaped < in %q", md)
		}
	})
}
