package segment

import (
	"bytes"
	"encoding/json"
)

func (g *gen) block(depth int) obj {
	para := func() obj { return obj{"type": "paragraph", "content": g.inline()} }
	list := func(typ, item string, attrs obj) obj {
		var items []any
		for i := 0; i <= g.r.Intn(2); i++ {
			c := []any{para()}
			if depth < 3 && g.r.Intn(3) == 0 {
				c = append(c, g.block(depth+1))
			}
			it := obj{"type": item, "content": c}
			if attrs != nil {
				it["attrs"] = attrs
			}
			items = append(items, it)
		}
		return obj{"type": typ, "content": items}
	}
	switch g.r.Intn(9) {
	case 0:
		return obj{"type": "heading", "attrs": obj{"level": 2}, "content": g.inline()}
	case 1:
		return list("bulletList", "listItem", nil)
	case 2:
		return list("taskList", "taskItem", obj{"checked": true})
	case 3:
		return obj{"type": "blockquote", "content": []any{para(), para()}}
	case 4:
		cell := func(t string) obj { return obj{"type": t, "attrs": obj{"colspan": 1}, "content": []any{para()}} }
		return obj{"type": "table", "content": []any{obj{"type": "tableRow", "content": []any{cell("tableHeader"), cell("tableCell")}}}}
	case 5:
		return obj{"type": "codeBlock", "attrs": obj{"language": "go"}, "content": []any{obj{"type": "text", "text": "x := 1 // https://c.example"}}}
	case 6:
		return obj{"type": "horizontalRule"}
	}
	return para()
}

func (g *gen) doc() []byte {
	var c []any
	for i := 0; i <= g.r.Intn(4); i++ {
		c = append(c, g.block(0))
	}
	return enc(obj{"type": "doc", "content": c})
}

func enc(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}
