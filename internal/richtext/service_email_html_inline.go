package richtext

import (
	"strconv"
	"strings"
)

func (c *htmlCtx) inline(kids []map[string]any) string {
	var out strings.Builder
	for _, k := range kids {
		typ, _ := k["type"].(string)
		switch typ {
		case "text":
			out.WriteString(c.text(k))
		case "hardBreak":
			out.WriteString("<br>")
		case "mention":
			out.WriteString("<span>@" + escHTML(resolveUser(c.r, attrStr(k, "user_id"))) + "</span>")
		case "issueLink":
			key, href := resolveIssue(c.r, attrStr(k, "issue_id"))
			out.WriteString(anchor(href, escHTML(key), "<span>"+escHTML(key)+"</span>"))
		case "emoji":
			out.WriteString(escHTML(":" + attrStr(k, "shortcode") + ":"))
		case "image":
			out.WriteString(c.image(k))
		}
	}
	return out.String()
}

// anchor wraps inner in a hardened link when href passes the allow-list, otherwise it returns fallback.
func anchor(href, inner, fallback string) string {
	u, ok := safeURL(href, linkSchemes)
	if !ok {
		return fallback
	}
	return `<a href="` + escHTML(u) + `" ` + linkRel + ">" + inner + "</a>"
}

func (c *htmlCtx) text(n map[string]any) string {
	raw, _ := n["text"].(string)
	m := marksOf(n)
	out := escHTML(raw)
	if m.code {
		out = "<code>" + out + "</code>"
	}
	for _, w := range []struct {
		on  bool
		tag string
	}{{m.strike, "s"}, {m.italic, "em"}, {m.bold, "strong"}} {
		if w.on {
			out = "<" + w.tag + ">" + out + "</" + w.tag + ">"
		}
	}
	return anchor(m.href, out, out)
}

func (c *htmlCtx) image(n map[string]any) string {
	alt := escHTML(attrStr(n, "alt"))
	src, ok := safeURL(resolveFile(c.r, attrStr(n, "file_id")), imageSchemes)
	if !ok {
		return alt
	}
	w := ""
	if v := attrInt(n, "width"); v > 0 {
		w = ` width="` + strconv.Itoa(v) + `"`
	}
	return `<img src="` + escHTML(src) + `" alt="` + alt + `"` + w + ">"
}
