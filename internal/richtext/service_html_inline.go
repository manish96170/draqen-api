package richtext

import "strconv"

func (w *htmlWriter) inline(kids []map[string]any) {
	for _, k := range kids {
		typ, _ := k["type"].(string)
		switch typ {
		case "text":
			w.text(k)
		case "hardBreak":
			w.b.WriteString("<br>")
		case "mention":
			w.mention(k)
		case "issueLink":
			w.issueLink(k)
		case "emoji":
			w.b.WriteString(escHTML(":" + attrStr(k, "shortcode") + ":"))
		case "image":
			w.b.WriteString(w.image(k))
		}
	}
}

func (w *htmlWriter) mention(n map[string]any) {
	if !w.p.labels || w.o.UserLabel == nil {
		return
	}
	if l, ok := w.o.UserLabel(attrStr(n, "user_id")); ok && cleanText(l) != "" {
		w.b.WriteString("<span>@" + escHTML(l) + "</span>")
	}
}

func (w *htmlWriter) issueLink(n map[string]any) {
	if !w.p.labels || w.o.IssueKey == nil {
		return
	}
	if k, ok := w.o.IssueKey(attrStr(n, "issue_id")); ok && cleanText(k) != "" {
		w.b.WriteString("<span>" + escHTML(k) + "</span>")
	}
}

func (w *htmlWriter) text(n map[string]any) {
	raw, _ := n["text"].(string)
	m := marksOf(n)
	open, closer := "", ""
	if href, ok := w.href(m.href); m.href != "" && ok {
		open += `<a href="` + escHTML(href) + `" ` + linkRelKB + ">"
		closer = "</a>" + closer
	}
	for _, t := range []struct {
		on  bool
		tag string
	}{{m.bold, "strong"}, {m.italic, "em"}, {m.strike, "s"}, {m.code, "code"}} {
		if t.on {
			open += "<" + t.tag + ">"
			closer = "</" + t.tag + ">" + closer
		}
	}
	w.b.WriteString(open + escHTML(raw) + closer)
}

func (w *htmlWriter) image(n map[string]any) string {
	alt := escHTML(attrStr(n, "alt"))
	src, ok := w.imageSrc(attrStr(n, "file_id"))
	if !ok {
		return alt
	}
	width := ""
	if v := attrInt(n, "width"); v > 0 {
		width = ` width="` + strconv.Itoa(v) + `"`
	}
	return `<img src="` + escHTML(src) + `" alt="` + alt + `"` + width + ` loading="lazy" decoding="async">`
}
