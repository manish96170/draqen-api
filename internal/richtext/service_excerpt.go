package richtext

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const (
	defaultExcerptBlocks = 3
	maxExcerptBlocks     = 50
	defaultExcerptChars  = 300
	ellipsis             = "\u2026"
)

// Excerpt returns a valid Doc made of the leading top-level blocks of d: at most MaxBlocks blocks and, where text can be cut
// safely, about MaxChars characters. A paragraph or heading with plain inline content is cut at a rune boundary and ends with
// an ellipsis; lists, tables, quotes and code blocks are kept whole or left out (the first block is always kept, so MaxChars
// is soft for them). With HeadingAnchor the excerpt starts at that top-level heading and ends before the next heading of the
// same or a higher level. The output is built from the canonical tree, so it never holds partial markup.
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
	used := 0
	for _, b := range blocks {
		if len(out) == maxBlocks {
			break
		}
		if maxChars < 0 {
			out = append(out, b)
			continue
		}
		n := utf8.RuneCountInString(textOf(b))
		if used+n <= maxChars {
			out = append(out, b)
			used += n
			continue
		}
		if cut, ok := truncateBlock(b, maxChars-used); ok && maxChars-used > 0 {
			out = append(out, cut)
		} else if len(out) == 0 {
			out = append(out, b)
		}
		break
	}
	return out
}

// truncateBlock cuts a paragraph or heading made only of text nodes to budget runes plus an ellipsis.
func truncateBlock(b map[string]any, budget int) (map[string]any, bool) {
	if b["type"] != "paragraph" && b["type"] != "heading" {
		return nil, false
	}
	kids := kidsOf(b)
	var out []any
	for _, k := range kids {
		if k["type"] != "text" {
			return nil, false
		}
		s, _ := k["text"].(string)
		if budget <= 0 {
			break
		}
		r := []rune(s)
		if len(r) > budget {
			s, budget = strings.TrimRight(string(r[:budget]), " \t\n")+ellipsis, 0
		} else {
			budget -= len(r)
		}
		c := map[string]any{}
		for key, v := range k {
			c[key] = v
		}
		c["text"] = s
		out = append(out, c)
	}
	res := map[string]any{"type": b["type"], "content": out}
	if a, ok := b["attrs"]; ok {
		res["attrs"] = a
	}
	return res, len(out) > 0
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
