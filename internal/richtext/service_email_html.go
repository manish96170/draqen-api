package richtext

import (
	"strconv"
	"strings"
)

const linkRel = `rel="noopener noreferrer nofollow ugc" target="_blank"`

type htmlCtx struct{ r LinkResolver }

// ToEmailHTML serialises a document as an HTML fragment for notification emails. Only a fixed set of tags is ever written and
// no HTML of the document survives: every text and attribute value is escaped, URLs pass the scheme allow-list, links carry
// rel and target hardening, and no inline styles, scripts or event attributes are produced. The resolver supplies labels and
// image URLs (nil: "@user", "issue", images fall back to their alt text).
func ToEmailHTML(d Doc, r LinkResolver) (out string, err error) {
	defer recoverRender(&out, &err)
	root, err := loadDoc(d)
	if root == nil || err != nil {
		return "", err
	}
	out, err = (&htmlCtx{r: r}).blocks(kidsOf(root), 1)
	if err == nil && len(out) > maxOutput {
		return "", bad("doc", codeTooLarge)
	}
	return out, err
}

func escHTML(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&#34;", "'", "&#39;").Replace(cleanText(s))
}

func (c *htmlCtx) blocks(kids []map[string]any, depth int) (string, error) {
	if depth > maxRenderDepth {
		return "", bad("doc", codeTooDeep)
	}
	var b strings.Builder
	for _, k := range kids {
		s, err := c.block(k, depth)
		if err != nil {
			return "", err
		}
		if b.WriteString(s); b.Len() > maxOutput {
			return "", bad("doc", codeTooLarge)
		}
	}
	return b.String(), nil
}

func (c *htmlCtx) block(n map[string]any, depth int) (string, error) {
	typ, _ := n["type"].(string)
	switch typ {
	case "paragraph":
		if len(kidsOf(n)) == 0 {
			return "", nil
		}
		return "<p>" + c.inline(kidsOf(n)) + "</p>", nil
	case "heading":
		h := "h" + strconv.Itoa(min(max(attrInt(n, "level"), 1), 3))
		return "<" + h + ">" + c.inline(kidsOf(n)) + "</" + h + ">", nil
	case "codeBlock":
		return codeBlockHTML(attrStr(n, "language"), textOfKids(n)), nil
	case "horizontalRule":
		return "<hr>", nil
	case "image":
		if img := c.image(n); img != "" {
			return "<p>" + img + "</p>", nil
		}
		return "", nil
	case "blockquote":
		in, err := c.blocks(kidsOf(n), depth+1)
		return "<blockquote>" + in + "</blockquote>", err
	case "bulletList", "orderedList", "taskList":
		return c.list(n, typ, depth)
	case "table":
		return c.table(n, depth)
	}
	return "", nil
}

func codeBlockHTML(lang, text string) string {
	cls := ""
	if lang != "" {
		cls = ` class="language-` + escHTML(lang) + `"`
	}
	return "<pre><code" + cls + ">" + escHTML(text) + "</code></pre>"
}

func (c *htmlCtx) list(n map[string]any, typ string, depth int) (string, error) {
	tag, open := "ul", "<ul>"
	if typ == "orderedList" {
		tag, open = "ol", "<ol>"
		if s := attrInt(n, "start"); s > 1 {
			open = `<ol start="` + strconv.Itoa(s) + `">`
		}
	}
	var b strings.Builder
	b.WriteString(open)
	for _, item := range kidsOf(n) {
		kids, lead := kidsOf(item), ""
		if typ == "taskList" {
			lead = map[bool]string{false: "\u2610 ", true: "\u2611 "}[attrBool(item, "checked")]
		}
		b.WriteString("<li>" + lead)
		if len(kids) > 0 && kids[0]["type"] == "paragraph" {
			b.WriteString(c.inline(kidsOf(kids[0])))
			kids = kids[1:]
		}
		in, err := c.blocks(kids, depth+1)
		if err != nil {
			return "", err
		}
		b.WriteString(in + "</li>")
	}
	b.WriteString("</" + tag + ">")
	return b.String(), nil
}

func (c *htmlCtx) table(n map[string]any, depth int) (string, error) {
	var b strings.Builder
	b.WriteString(`<table border="1" cellspacing="0" cellpadding="4"><tbody>`)
	for _, row := range kidsOf(n) {
		b.WriteString("<tr>")
		for _, cell := range kidsOf(row) {
			tag := map[bool]string{false: "td", true: "th"}[cell["type"] == "tableHeader"]
			in, err := c.blocks(kidsOf(cell), depth+2)
			if err != nil {
				return "", err
			}
			b.WriteString("<" + tag + spanAttr(cell, "colspan") + spanAttr(cell, "rowspan") + ">" + in + "</" + tag + ">")
		}
		b.WriteString("</tr>")
	}
	b.WriteString("</tbody></table>")
	return b.String(), nil
}

func spanAttr(cell map[string]any, k string) string {
	if v := attrInt(cell, k); v > 1 {
		return " " + k + `="` + strconv.Itoa(v) + `"`
	}
	return ""
}
