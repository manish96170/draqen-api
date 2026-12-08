package richtext

import (
	"strings"
	"testing"
)

func deepQuote(n int) map[string]any {
	leaf := map[string]any{"type": "paragraph"}
	for i := 0; i < n; i++ {
		leaf = map[string]any{"type": "blockquote", "content": []any{leaf}}
	}
	return leaf
}

// The renderers recurse on trees that Normalize already bounds to depth 20; their own guard is tested on trees that bypass it.
func TestRenderDepthBounded(t *testing.T) {
	deep := deepQuote(100000)
	if _, err := (&mdCtx{}).blocks(kidsOf(map[string]any{"content": []any{deep}}), 1); err == nil {
		t.Error("markdown renderer recursed without bound")
	}
	if _, err := (&htmlCtx{}).blocks(kidsOf(map[string]any{"content": []any{deep}}), 1); err == nil {
		t.Error("html renderer recursed without bound")
	}
	fine := deepQuote(maxRenderDepth - 2)
	if _, err := (&mdCtx{}).blocks([]map[string]any{fine}, 1); err != nil {
		t.Errorf("depth within the bound refused: %v", err)
	}
}

func TestPublicDepthAndSizeLimits(t *testing.T) {
	deep := nested(`{"type":"blockquote","content":[`, para(txt("x")), `]}`, 25)
	for name, fn := range map[string]func(Doc) error{
		"md":   func(d Doc) error { _, e := ToMarkdown(d); return e },
		"html": func(d Doc) error { _, e := ToEmailHTML(d, nil); return e },
	} {
		wantErr(t, fn(Doc{Schema: 1, Doc: []byte(docOf(deep))}), codeTooDeep, "")
		huge := docOf(para(txt(strings.Repeat("x", 1<<21))))
		wantErr(t, fn(Doc{Schema: 1, Doc: []byte(huge)}), codeTooLarge, "")
		if t.Failed() {
			t.Fatal(name)
		}
	}
}

// Normalize caps the text at 1 MiB, so the output cap is a second line of defence; it is tested on trees that bypass Normalize.
func TestOutputBounded(t *testing.T) {
	big := strings.Repeat("x", 1<<20)
	var kids []map[string]any
	for i := 0; i < 9; i++ {
		kids = append(kids, map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": big}}})
	}
	if _, err := (&mdCtx{}).blocks(kids, 1); err == nil {
		t.Error("markdown output not capped")
	}
	if _, err := (&htmlCtx{}).blocks(kids, 1); err == nil {
		t.Error("html output not capped")
	}
}
