package richtext

import "strings"

type mdState struct {
	parts   []mdPart
	atStart bool
	flat    bool
	table   bool
}

// inline renders inline nodes; flat (headings, table cells) turns every line break into a space; table also escapes pipes in code.
func (c *mdCtx) inline(kids []map[string]any, flat, table bool) string {
	st := &mdState{atStart: !flat, flat: flat, table: table}
	for _, k := range kids {
		typ, _ := k["type"].(string)
		switch typ {
		case "text":
			c.text(st, k)
			continue
		case "hardBreak":
			st.add(map[bool]string{false: "\\\n", true: " "}[flat])
			st.atStart = !flat
			continue
		case "mention":
			st.add("@" + mdEscape(resolveUser(c.r, attrStr(k, "user_id")), false, true))
		case "issueLink":
			st.add(c.issue(k))
		case "emoji":
			st.add(mdEscape(":"+attrStr(k, "shortcode")+":", false, true))
		case "image":
			md, _ := c.image(k)
			st.add(md)
		}
		st.atStart = false
	}
	return assemble(st.parts)
}

func (c *mdCtx) issue(k map[string]any) string {
	key, href := resolveIssue(c.r, attrStr(k, "issue_id"))
	label := mdEscape(key, false, true)
	if u, ok := safeURL(href, linkSchemes); ok {
		return "[" + label + "](" + mdDest(u) + ")"
	}
	return label
}

// image returns the Markdown image; without a usable URL it returns the escaped alt text and false.
func (c *mdCtx) image(n map[string]any) (string, bool) {
	alt := mdEscape(cleanText(attrStr(n, "alt")), false, true)
	src := resolveFile(c.r, attrStr(n, "file_id"))
	if c.r == nil {
		src = "/v1/files/" + attrStr(n, "file_id")
	}
	if u, ok := safeURL(src, imageSchemes); ok {
		return "![" + alt + "](" + mdDest(u) + ")", true
	}
	return alt, false
}

func (st *mdState) add(s string) { st.parts = append(st.parts, mdPart{s: s}) }

func (c *mdCtx) text(st *mdState, n map[string]any) {
	raw, _ := n["text"].(string)
	raw = cleanText(raw)
	m := marksOf(n)
	p := mdPart{m: m}
	if m.code {
		p.s, p.raw, p.table = codeSpan(raw, st.table), raw, st.table
	} else {
		p.s = mdEscape(raw, st.atStart, st.flat)
	}
	if u, ok := safeURL(m.href, linkSchemes); ok && strings.TrimSpace(p.s) != "" {
		p.link = mdDest(u)
	}
	st.parts = append(st.parts, p)
	switch { // text that wrote nothing (blanks at a line start) leaves the next text at the line start
	case strings.HasSuffix(p.s, "\n") && !st.flat:
		st.atStart = true
	case p.s != "":
		st.atStart = false
	}
}

func codeSpan(s string, table bool) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if table {
		s = strings.ReplaceAll(s, "|", `\|`)
	}
	pad := ""
	if t := strings.TrimSpace(s); t != "" && (strings.HasPrefix(s, " ") || strings.HasSuffix(s, " ") || t[0] == '`' || t[len(t)-1] == '`') {
		pad = " "
	}
	fence := strings.Repeat("`", longestRun(s, '`')+1)
	return fence + pad + s + pad + fence
}
