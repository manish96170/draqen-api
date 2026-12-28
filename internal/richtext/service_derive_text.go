package richtext

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// textOf derives the plain text of a canonical node: blocks are joined by a newline (an empty block keeps its separator),
// table cells by a tab, a hardBreak is a newline; an emoji is :shortcode:, an image its alt text. Mentions and issue links
// contribute nothing: client labels are never stored or indexed (RULE-5), the viewer's read resolves them.
func textOf(n map[string]any) string {
	typ, _ := n["type"].(string)
	attrs, _ := n["attrs"].(map[string]any)
	str := func(m map[string]any, k string) string { s, _ := m[k].(string); return s }
	switch typ {
	case "text":
		return str(n, "text")
	case "hardBreak":
		return "\n"
	case "image":
		return str(attrs, "alt")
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
		parts = append(parts, textOf(km))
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
	case float64: // canonical numbers are integers (attribute ranges), re-read by json.Unmarshal
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case json.Number:
		b.WriteString(x.String())
	case string:
		enc := json.NewEncoder(b)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(x)
		b.Truncate(b.Len() - 1) // the encoder's newline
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

func isEmptyPara(n any) bool {
	m := n.(map[string]any)
	_, has := m["content"]
	return m["type"] == "paragraph" && !has
}

// mergeText joins adjacent text nodes that carry equal marks, one buffer per run (linear work).
func mergeText(kids []any) []any {
	var out []any
	var run []byte
	flush := func() {
		if run != nil {
			out[len(out)-1].(map[string]any)["text"] = string(run)
			run = nil
		}
	}
	for _, k := range kids {
		cur := k.(map[string]any)
		if n := len(out); n > 0 && cur["type"] == "text" {
			prev := out[n-1].(map[string]any)
			if prev["type"] == "text" && fmt.Sprint(prev["marks"]) == fmt.Sprint(cur["marks"]) {
				if run == nil {
					run = []byte(prev["text"].(string))
				}
				run = append(run, cur["text"].(string)...)
				continue
			}
		}
		flush()
		out = append(out, k)
	}
	flush()
	return out
}

// wireSize is the size of the envelope around doc as encoding/json writes it, which escapes < > & as six bytes each. The
// canonical output must stay under maxJSON in that form so that Normalize accepts its own marshalled output (idempotence).
func wireSize(doc []byte) int {
	return len(`{"schema":1,"doc":}`) + len(doc) + 5*(bytes.Count(doc, []byte("<"))+bytes.Count(doc, []byte(">"))+bytes.Count(doc, []byte("&")))
}
