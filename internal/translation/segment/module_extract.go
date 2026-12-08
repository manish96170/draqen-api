package segment

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"unicode"
)

// Container and textblock node types of F24 8.3. Other nodes (codeBlock, image, file, horizontalRule, unknown) are
// skipped and kept as they are.
var (
	containers = map[string]bool{"doc": true, "bulletList": true, "orderedList": true, "taskList": true, "listItem": true,
		"taskItem": true, "blockquote": true, "table": true, "tableRow": true, "tableCell": true, "tableHeader": true}
	textblocks = map[string]bool{"paragraph": true, "heading": true}
)

type walker struct {
	opt   Options
	nodes int
	out   []Block
}

// Extract cuts the translatable text out of a rich text document (the JSON of the `doc` member of the F05 envelope).
// Text nodes with the same marks become one run; code, mentions, issue links, emoji, hard breaks, images, URLs, e-mail
// addresses, @handles, #channels, :shortcodes: and known issue keys become p tokens.
func Extract(doc []byte, o Options) (*Extraction, error) {
	if len(doc) > MaxDocBytes {
		return nil, &Error{Code: CodeTooLarge}
	}
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	var root map[string]any
	if err := dec.Decode(&root); err != nil || root == nil || dec.More() {
		return nil, &Error{Code: CodeBadDoc}
	}
	w := &walker{opt: o}
	if err := w.node(root, nil, 0); err != nil {
		return nil, err
	}
	return &Extraction{Blocks: w.out, Mode: o.Mode, doc: root}, nil
}

func (w *walker) node(n map[string]any, path []int, depth int) error {
	if depth > MaxDepth {
		return &Error{Code: CodeTooDeep}
	}
	if w.nodes++; w.nodes > MaxNodes {
		return &Error{Code: CodeTooLarge}
	}
	typ, _ := n["type"].(string)
	kids, _ := n["content"].([]any)
	switch {
	case textblocks[typ] && len(kids) > 0:
		b, err := w.block(kids, path)
		if err != nil {
			return err
		}
		w.out = append(w.out, b)
	case containers[typ]:
		for i, k := range kids {
			if m, ok := k.(map[string]any); ok {
				if err := w.node(m, append(path[:len(path):len(path)], i), depth+1); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// simpleText reports whether n is a plain text node (type, text and marks only) and gives its marks.
func simpleText(n map[string]any) (string, []any, bool) {
	s, ok := n["text"].(string)
	if n["type"] != "text" || !ok {
		return "", nil, false
	}
	for k := range n {
		if k != "type" && k != "text" && k != "marks" {
			return "", nil, false
		}
	}
	marks, _ := n["marks"].([]any)
	return s, marks, true
}

func hasCode(marks []any) bool {
	for _, m := range marks {
		if mm, _ := m.(map[string]any); mm["type"] == "code" {
			return true
		}
	}
	return false
}

func (w *walker) block(kids []any, path []int) (Block, error) {
	b := newBuilder(w.opt)
	b.blk.Path = path
	for i := 0; i < len(kids); {
		w.nodes++
		n, _ := kids[i].(map[string]any)
		s, marks, ok := simpleText(n)
		if !ok || hasCode(marks) {
			b.hold(Held{Node: n})
			i++
			continue
		}
		text := s
		for i++; i < len(kids); i++ {
			m, _ := kids[i].(map[string]any)
			s2, marks2, ok2 := simpleText(m)
			if !ok2 || !reflect.DeepEqual(marks, marks2) {
				break
			}
			w.nodes++
			text += s2
		}
		b.run(text, marks)
	}
	if w.nodes > MaxNodes {
		return Block{}, &Error{Code: CodeTooLarge}
	}
	return b.finish()
}

// ExtractText makes the one block of a plain text input (one run, no marks).
func ExtractText(s string, o Options) (Block, error) {
	b := newBuilder(o)
	b.run(s, nil)
	return b.finish()
}

func hasWord(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
}
