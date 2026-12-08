package richtext

import "strings"

type mdState struct {
	b       strings.Builder
	atStart bool
	flat    bool
}

// inline renders inline nodes; flat (headings, table cells) turns every line break into a space.
func (c *mdCtx) inline(kids []map[string]any, flat bool) string {
	st := &mdState{atStart: !flat, flat: flat}
	for _, k := range kids {
		typ, _ := k["type"].(string)
		switch typ {
		case "text":
			c.text(st, k)
			continue
		case "hardBreak":
			st.b.WriteString(map[bool]string{false: "\\\n", true: " "}[flat])
			st.atStart = !flat
			continue
		case "mention":
			st.b.WriteString("@" + mdEscape(resolveUser(c.r, attrStr(k, "user_id")), false, true))
		case "issueLink":
			st.b.WriteString(c.issue(k))
		case "emoji":
			st.b.WriteString(mdEscape(":"+attrStr(k, "shortcode")+":", false, true))
		case "image":
			md, _ := c.image(k)
			st.b.WriteString(md)
		}
		st.atStart = false
	}
	return st.b.String()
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

func (c *mdCtx) text(st *mdState, n map[string]any) {
	raw, _ := n["text"].(string)
	raw = cleanText(raw)
	m := marksOf(n)
	var core string
	if m.code {
		core = wrapEmphasis(codeSpan(raw, st.flat), m)
	} else {
		core = wrapEmphasis(mdEscape(raw, st.atStart, st.flat), m)
	}
	if u, ok := safeURL(m.href, linkSchemes); ok && strings.TrimSpace(core) != "" {
		core = "[" + core + "](" + mdDest(u) + ")"
	}
	st.b.WriteString(core)
	st.atStart = strings.HasSuffix(raw, "\n") && !st.flat
}

// wrapEmphasis keeps the whitespace at both ends outside the delimiters, where CommonMark would not accept it.
func wrapEmphasis(s string, m markSet) string {
	core := strings.Trim(s, " \t\n")
	if core == "" || (!m.bold && !m.italic && !m.strike) {
		return s
	}
	i := strings.Index(s, core)
	lead, trail := s[:i], s[i+len(core):]
	if m.strike {
		core = "~~" + core + "~~"
	}
	if m.italic {
		core = "*" + core + "*"
	}
	if m.bold {
		core = "**" + core + "**"
	}
	return lead + core + trail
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
