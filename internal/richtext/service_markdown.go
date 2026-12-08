package richtext

import "strings"

type mdCtx struct{ r LinkResolver }

// ToMarkdown serialises a document as CommonMark with GFM tables and task lists. Text is escaped so that no character of a
// document can start Markdown or HTML syntax, and the output never contains raw HTML. Mentions, issue links and images need a
// resolver (see LinkResolver); here they render as "@user", "issue" and a relative /v1/files/<id> image.
//
// One paragraph stays one block: a blank line inside a text node becomes a backslash hard break, trailing blanks and hard
// breaks at the end of a block are dropped, GFM autolink triggers ("www.", "://", "@") are backslash-escaped, and an emphasis
// mark that CommonMark cannot open or close at its position (flanking rules) is dropped while its text is kept.
func ToMarkdown(d Doc) (string, error) { return toMarkdown(d, nil) }

func toMarkdown(d Doc, r LinkResolver) (out string, err error) {
	defer recoverRender(&out, &err)
	root, err := loadDoc(d)
	if root == nil || err != nil {
		return "", err
	}
	c := &mdCtx{r: r}
	lines, err := c.blocks(kidsOf(root), 1)
	if err != nil {
		return "", err
	}
	out = strings.Join(lines, "\n")
	if len(out) > maxOutput {
		return "", bad("doc", codeTooLarge)
	}
	return out + "\n", nil
}

func (c *mdCtx) blocks(kids []map[string]any, depth int) ([]string, error) {
	return c.blocksIn(kids, depth, false)
}

// blocksIn joins blocks with blank lines; in a list item (tight) a list directly after a paragraph needs none.
func (c *mdCtx) blocksIn(kids []map[string]any, depth int, tight bool) ([]string, error) {
	if depth > maxRenderDepth {
		return nil, bad("doc", codeTooDeep)
	}
	var out []string
	size, prev, flip, last := 0, "", false, ""
	for _, k := range kids {
		typ, _ := k["type"].(string)
		g := listGroup(typ)
		flip = g != "" && g == prev && !flip
		lines, err := c.block(k, typ, depth, flip)
		if err != nil {
			return nil, err
		}
		if len(lines) == 0 {
			continue
		}
		if len(out) > 0 && (!tight || last != "paragraph" || g == "" || c.needsBlank(k)) {
			out = append(out, "")
		}
		out, prev, last = append(out, lines...), g, typ
		for _, l := range lines {
			size += len(l) + 1
		}
		if size > maxOutput {
			return nil, bad("doc", codeTooLarge)
		}
	}
	return out, nil
}

// listGroup tells which lists would merge when adjacent; the marker alternates between them.
func listGroup(t string) string {
	switch t {
	case "bulletList", "taskList":
		return "b"
	case "orderedList":
		return "o"
	}
	return ""
}

func (c *mdCtx) block(n map[string]any, typ string, depth int, flip bool) ([]string, error) {
	switch typ {
	case "paragraph":
		return splitLines(tidyParagraph(c.inline(kidsOf(n), false, false))), nil
	case "heading":
		return c.heading(n), nil
	case "codeBlock":
		return codeFence(attrStr(n, "language"), textOfKids(n)), nil
	case "horizontalRule":
		return []string{"---"}, nil
	case "image":
		return splitLines(c.imageBlock(n)), nil
	case "blockquote":
		sub, err := c.blocks(kidsOf(n), depth+1)
		if len(sub) == 0 {
			sub = []string{""}
		}
		return prefixLines(sub, "> ", "> "), err
	case "bulletList", "orderedList", "taskList":
		return c.list(n, typ, depth, flip)
	case "table":
		return c.table(n, depth)
	}
	return nil, nil
}

func (c *mdCtx) heading(n map[string]any) []string {
	level := min(max(attrInt(n, "level"), 1), 6)
	text := strings.TrimSpace(c.inline(kidsOf(n), true, false))
	if strings.HasSuffix(text, "#") {
		text = text[:len(text)-1] + `\#`
	}
	return []string{strings.Repeat("#", level) + " " + text}
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// prefixLines puts first before the first line and rest before the others; blank lines keep only the trimmed prefix.
func prefixLines(lines []string, first, rest string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		p := rest
		if i == 0 {
			p = first
		}
		if l == "" {
			p = strings.TrimRight(p, " ")
		}
		out[i] = p + l
	}
	return out
}

// codeFence uses a fence longer than any backtick run in the text, so the content cannot close it.
func codeFence(lang, text string) []string {
	fence := strings.Repeat("`", max(3, longestRun(text, '`')+1))
	lines := append([]string{fence + lang}, strings.Split(strings.TrimSuffix(text, "\n"), "\n")...)
	return append(lines, fence)
}

func longestRun(s string, ch byte) int {
	best, cur := 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] == ch {
			cur++
		} else {
			cur = 0
		}
		best = max(best, cur)
	}
	return best
}

func (c *mdCtx) imageBlock(n map[string]any) string {
	if md, ok := c.image(n); ok {
		return md
	}
	return mdEscape(cleanText(attrStr(n, "alt")), true, true)
}
