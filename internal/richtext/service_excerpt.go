package richtext

import (
	"bytes"
	"encoding/json"
)

const (
	defaultExcerptBlocks = 3
	maxExcerptBlocks     = 50
	defaultExcerptChars  = 300
	ellipsis             = "\u2026"
)

// Excerpt returns a valid Doc made of the leading top-level blocks of d: at most MaxBlocks blocks and, unless MaxChars is
// negative, a text of at most MaxChars runes plus one for the ellipsis: utf8 rune count of ToText(Excerpt(d)) <= MaxChars+1
// (so MaxChars 1 gives at most 2 runes). Text is cut at a rune boundary with its marks kept and ends with an ellipsis; leaves
// that do not fit (emoji, images) are dropped; lists, tables and quotes keep a prefix of their children. The budget counts
// the separators ToText writes between blocks, items and cells. The first block is always clipped, never kept whole, so the
// excerpt may be empty when not even its first leaf fits. With HeadingAnchor the excerpt starts at that top-level heading
// and ends before the next heading of the same or a higher level. The output is built from whole canonical nodes, so it
// never holds partial markup.
func Excerpt(d Doc, o ExcerptOptions) (Doc, error) {
	root, err := loadDoc(d)
	if root == nil || err != nil {
		return Doc{Schema: 1}, err
	}
	blocks := kidsOf(root)
	if o.HeadingAnchor != "" {
		if blocks, err = sectionOf(root, blocks, o.HeadingAnchor); err != nil {
			return Doc{}, err
		}
	}
	if o.StripPrivate {
		blocks = stripPrivate(blocks)
	}
	kept := cutBlocks(blocks, blockLimit(o.MaxBlocks), charLimit(o.MaxChars))
	return packDoc(kept)
}

func blockLimit(n int) int {
	if n <= 0 {
		return defaultExcerptBlocks
	}
	return min(n, maxExcerptBlocks)
}

func charLimit(n int) int {
	if n == 0 {
		return defaultExcerptChars
	}
	return n
}

func sectionOf(root map[string]any, blocks []map[string]any, anchor string) ([]map[string]any, error) {
	start, level := -1, 0
	for _, h := range collectHeadings(root) {
		if h.ID == anchor && !h.nested {
			start, level = h.top, h.Level
			break
		}
	}
	if start < 0 {
		return nil, ErrAnchorNotFound
	}
	end := len(blocks)
	for i := start + 1; i < len(blocks); i++ {
		if blocks[i]["type"] == "heading" && attrInt(blocks[i], "level") <= level {
			end = i
			break
		}
	}
	return blocks[start:end], nil
}

func cutBlocks(blocks []map[string]any, maxBlocks, maxChars int) []map[string]any {
	var out []map[string]any
	bud := &clipBudget{left: maxChars}
	for _, b := range blocks {
		if len(out) == maxBlocks {
			break
		}
		if maxChars < 0 {
			out = append(out, b)
			continue
		}
		if bud.left <= 0 {
			break
		}
		trial := *bud
		if len(out) > 0 {
			trial.left-- // the newline ToText writes between blocks
			if trial.left <= 0 {
				break
			}
		}
		cut, _ := clip(b, &trial)
		textual := b["type"] == "paragraph" || b["type"] == "heading"
		if trial.cut && len(out) > 0 && !textual {
			break
		}
		if cut != nil {
			out = append(out, cut)
		}
		*bud = trial
		if bud.cut {
			break
		}
	}
	return out
}

func packDoc(blocks []map[string]any) (Doc, error) {
	content := make([]any, len(blocks))
	for i, b := range blocks {
		content[i] = b
	}
	var buf bytes.Buffer
	encode(&buf, map[string]any{"type": "doc", "content": content})
	if len(blocks) == 0 {
		return Doc{Schema: 1}, nil
	}
	env, _ := json.Marshal(Doc{Schema: 1, Doc: buf.Bytes()})
	d, err := Normalize(env, Options{Profile: ProfileDocument})
	return d.Canonical, err
}
