package richtext

import (
	"encoding/json"
	"math/rand"
	"strconv"
	"testing"
)

func randBlock(r *rand.Rand, depth int, noCode bool) map[string]any {
	para := map[string]any{"type": "paragraph", "content": randInline(r, noCode)}
	if depth >= 4 {
		return para
	}
	item := func(typ string) map[string]any {
		n := map[string]any{"type": typ, "content": []any{para, randBlock(r, depth+1, noCode)}}
		if typ == "taskItem" {
			n["attrs"] = map[string]any{"checked": r.Intn(2) == 0}
		}
		return n
	}
	cell := func(typ string) map[string]any {
		return map[string]any{"type": typ, "content": []any{para}}
	}
	switch r.Intn(9) {
	case 0:
		return map[string]any{"type": "heading", "attrs": map[string]any{"level": r.Intn(3) + 1}, "content": randInline(r, noCode)}
	case 1:
		return map[string]any{"type": "bulletList", "content": []any{item("listItem"), item("listItem")}}
	case 2:
		return map[string]any{"type": "orderedList", "content": []any{item("listItem")}}
	case 3:
		return map[string]any{"type": "taskList", "content": []any{item("taskItem")}}
	case 4:
		return map[string]any{"type": "blockquote", "content": []any{para, randBlock(r, depth+1, noCode)}}
	case 5:
		if !noCode {
			return map[string]any{"type": "codeBlock", "attrs": map[string]any{"language": "go"}, "content": []any{jtxt(randText(r))}}
		}
	case 6:
		row := map[string]any{"type": "tableRow", "content": []any{cell("tableHeader"), cell("tableCell")}}
		return map[string]any{"type": "table", "content": []any{row, row}}
	case 7:
		return map[string]any{"type": "horizontalRule"}
	}
	return para
}

func randDoc(r *rand.Rand, noCode bool) Doc {
	var blocks []any
	for i := r.Intn(4) + 1; i > 0; i-- {
		blocks = append(blocks, randBlock(r, 0, noCode))
	}
	b, _ := json.Marshal(map[string]any{"type": "doc", "content": blocks})
	return Doc{Schema: 1, Doc: b}
}

func TestSerialisersProperties(t *testing.T) {
	for seed := int64(0); seed < 600; seed++ {
		r := rand.New(rand.NewSource(seed))
		noCode := seed%2 == 0
		d := randDoc(r, noCode)
		md, err := toMarkdown(d, fakeResolver{})
		if err != nil {
			t.Fatalf("seed %d: %v\n%s", seed, err, d.Doc)
		}
		html, err := ToEmailHTML(d, fakeResolver{})
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		checkHTML(t, html)
		if noCode && hasRawLT(md) {
			t.Fatalf("seed %d: unescaped < in markdown:\n%s\n%s", seed, d.Doc, md)
		}
		checkRoundTrip(t, "property seed "+strconv.FormatInt(seed, 10), d)
		md2, _ := toMarkdown(d, fakeResolver{})
		html2, _ := ToEmailHTML(d, fakeResolver{})
		if md != md2 || html != html2 {
			t.Fatalf("seed %d: not deterministic", seed)
		}
		if len(md) > maxOutput || len(html) > maxOutput {
			t.Fatalf("seed %d: output unbounded", seed)
		}
	}
}
