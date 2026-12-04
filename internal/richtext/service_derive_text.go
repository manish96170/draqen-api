package richtext

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
)

// textOf derives the plain text of a canonical node: blocks are joined by a newline, table cells by a tab, a hardBreak is a
// newline; mentions and links contribute their label, an emoji its :shortcode:, an image its alt text.
func textOf(n map[string]any) string {
	typ, _ := n["type"].(string)
	attrs, _ := n["attrs"].(map[string]any)
	str := func(m map[string]any, k string) string { s, _ := m[k].(string); return s }
	switch typ {
	case "text":
		return str(n, "text")
	case "hardBreak":
		return "\n"
	case "mention":
		if l := str(attrs, "label"); l != "" {
			return "@" + l
		}
		return ""
	case "issueLink", "image":
		return str(attrs, "label") + str(attrs, "alt")
	case "emoji":
		return ":" + str(attrs, "shortcode") + ":"
	}
	sep := "\n"
	switch typ {
	case "paragraph", "heading", "codeBlock":
		sep = ""
	case "tableRow":
		sep = "\t"
	}
	kids, _ := n["content"].([]any)
	parts := make([]string, 0, len(kids))
	for _, k := range kids {
		km, _ := k.(map[string]any)
		if s := textOf(km); s != "" || sep == "\t" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, sep)
}

// preview collapses whitespace and keeps the first 500 characters.
func preview(text string) string {
	f := strings.Join(strings.Fields(text), " ")
	n := 0
	for i := range f {
		if n == maxPreview {
			return f[:i]
		}
		n++
	}
	return f
}

func sortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// encode writes compact JSON with sorted object keys.
func encode(b *bytes.Buffer, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case json.Number:
		b.WriteString(x.String())
	case string:
		s, _ := json.Marshal(x)
		b.Write(s)
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			encode(b, e)
		}
		b.WriteByte(']')
	case map[string]any:
		b.WriteByte('{')
		for i, k := range sortedKeys(x) {
			if i > 0 {
				b.WriteByte(',')
			}
			encode(b, k)
			b.WriteByte(':')
			encode(b, x[k])
		}
		b.WriteByte('}')
	}
}

func (w *walker) keys(m map[string]any, typ string, sp spec, path string) error {
	for _, k := range sortedKeys(m) {
		switch {
		case k == "type" || k == "attrs":
		case k == "text" && typ == "text":
		case k == "marks" && typ == "text":
		case k == "marks":
			return bad(path+".marks", codeUnknownMark)
		case k == "content" && sp.kids != nil:
		default:
			return bad(path+"."+k, codeBadAttr)
		}
	}
	return nil
}
