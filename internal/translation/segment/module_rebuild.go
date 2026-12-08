package segment

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
)

func itoa(n int) string { return strconv.Itoa(n) }

func pathKey(p []int) string {
	var sb strings.Builder
	for _, i := range p {
		sb.WriteString(itoa(i))
		sb.WriteByte('/')
	}
	return sb.String()
}

// Rebuild is all-or-nothing: the first invalid text fails the whole document. For partial failure call
// Extraction.ValidateBlock per block and pass Block.Source for the blocks that failed.
//
// Rebuild puts the translated blocks back into a copy of the document and returns its JSON. translated[i] is the
// translation of Blocks[i].Source with the p and r tokens still in it (glossary tokens are already resolved); pass
// the Source itself for a block that was not translated. Every text is validated first. Nodes that are not text, all
// attributes and all marks are shared with the original unchanged; adjacent text with the same marks is merged.
func Rebuild(ex *Extraction, translated []string) ([]byte, error) {
	if ex == nil || ex.doc == nil {
		return nil, ErrNilExtraction
	}
	if len(translated) != len(ex.Blocks) {
		return nil, &Error{Code: CodeCount}
	}
	byPath := make(map[string]int, len(ex.Blocks))
	for i, s := range translated {
		b := blockAt(ex.Blocks, i)
		if err := Validate(b, ex.Mode, s); err != nil {
			return nil, err
		}
		byPath[pathKey(b.Path)] = i
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(rebuildNode(ex, ex.doc, nil, translated, byPath)); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func blockAt(bs []Block, i int) Block {
	if i < 0 || i >= len(bs) {
		return Block{}
	}
	return bs[i]
}

func rebuildNode(ex *Extraction, n any, path []int, tr []string, byPath map[string]int) any {
	m, ok := n.(map[string]any)
	if !ok {
		return n
	}
	typ, _ := m["type"].(string)
	kids, _ := m["content"].([]any)
	if i, found := byPath[pathKey(path)]; found && textblocks[typ] {
		return with(m, inlineNodes(ex.Blocks[i], ex.Mode, tr[i]))
	}
	if !containers[typ] {
		return n
	}
	out := make([]any, len(kids))
	for i, k := range kids {
		out[i] = rebuildNode(ex, k, append(path[:len(path):len(path)], i), tr, byPath)
	}
	return with(m, out)
}

func with(m map[string]any, content []any) map[string]any {
	c := make(map[string]any, len(m))
	for k, v := range m {
		c[k] = v
	}
	c["content"] = content
	return c
}

// inlineNodes turns one validated translated text into inline nodes.
func inlineNodes(b Block, mode Mode, s string) []any {
	toks, _ := Scan(s)
	var out []any
	var marks []any
	pos := 0
	text := func(to int) {
		out = appendText(out, UnescapeText(mode, s[pos:to]), marks)
	}
	for _, t := range toks {
		text(t.Start)
		pos = t.End
		switch t.Role {
		case Open:
			marks = b.Runs[t.N].Marks
		case Close:
			marks = nil
		default:
			out = appendHeld(out, b.Atoms[t.N])
		}
	}
	text(len(s))
	return out
}

func textNode(s string, marks []any) map[string]any {
	n := map[string]any{"type": "text", "text": s}
	if len(marks) > 0 {
		n["marks"] = marks
	}
	return n
}

func appendHeld(out []any, h Held) []any {
	if h.Node != nil {
		return append(out, h.Node)
	}
	return appendText(out, h.Text, h.Marks)
}

// appendText adds text, merging it into the previous node when that is a text node we made with the same marks.
func appendText(out []any, s string, marks []any) []any {
	if s == "" {
		return out
	}
	if n := len(out); n > 0 {
		if prev, ok := out[n-1].(map[string]any); ok && mergeable(prev, marks) {
			out[n-1] = textNode(prev["text"].(string)+s, marks)
			return out
		}
	}
	return append(out, textNode(s, marks))
}

func mergeable(prev map[string]any, marks []any) bool {
	if _, _, ok := simpleText(prev); !ok {
		return false
	}
	pm, _ := prev["marks"].([]any)
	return (len(pm) == 0 && len(marks) == 0) || reflect.DeepEqual(pm, marks)
}
