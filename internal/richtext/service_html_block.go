package richtext

import "strconv"

func (w *htmlWriter) checkSize() error {
	if w.b.Len() > maxOutput {
		return bad("doc", codeTooLarge)
	}
	return nil
}

func (w *htmlWriter) blocks(kids []map[string]any, depth int) error {
	if depth > maxRenderDepth {
		return bad("doc", codeTooDeep)
	}
	for _, k := range kids {
		if err := w.block(k, depth); err != nil {
			return err
		}
		if err := w.checkSize(); err != nil {
			return err
		}
	}
	return nil
}

func (w *htmlWriter) block(n map[string]any, depth int) error {
	typ, _ := n["type"].(string)
	switch typ {
	case "paragraph":
		w.wrap("p", "", n)
	case "heading":
		w.heading(n)
	case "codeBlock":
		w.codeBlock(n)
	case "horizontalRule":
		w.b.WriteString("<hr>")
	case "image":
		w.blockImage(n)
	case "blockquote":
		w.b.WriteString("<blockquote>")
		err := w.blocks(kidsOf(n), depth+1)
		w.b.WriteString("</blockquote>")
		return err
	case "bulletList", "orderedList", "taskList":
		return w.list(n, typ, depth)
	case "table":
		return w.table(n, depth)
	}
	return nil
}

func (w *htmlWriter) wrap(tag, attrs string, n map[string]any) {
	w.b.WriteString("<" + tag + attrs + ">")
	w.inline(kidsOf(n))
	w.b.WriteString("</" + tag + ">")
}

func (w *htmlWriter) heading(n map[string]any) {
	tag := "h" + strconv.Itoa(min(max(attrInt(n, "level"), 1), 3))
	id := w.slug.next(textOf(n))
	attrs := ""
	if !w.o.NoHeadingIDs {
		attrs = ` id="` + escHTML(id) + `"`
	}
	w.wrap(tag, attrs, n)
}

func (w *htmlWriter) codeBlock(n map[string]any) {
	cls := ""
	if lang := attrStr(n, "language"); lang != "" {
		cls = ` class="language-` + escHTML(lang) + `"`
	}
	w.b.WriteString("<pre><code" + cls + ">" + escHTML(textOfKids(n)) + "</code></pre>")
}

func (w *htmlWriter) blockImage(n map[string]any) {
	if img := w.image(n); img != "" {
		w.b.WriteString("<p>" + img + "</p>")
	}
}

func (w *htmlWriter) list(n map[string]any, typ string, depth int) error {
	tag, open := "ul", "<ul>"
	if typ == "orderedList" {
		tag, open = "ol", "<ol>"
		if s := attrInt(n, "start"); s > 1 {
			open = `<ol start="` + strconv.Itoa(s) + `">`
		}
	}
	w.b.WriteString(open)
	for _, item := range kidsOf(n) {
		kids := kidsOf(item)
		w.b.WriteString("<li>")
		if typ == "taskList" {
			w.b.WriteString(map[bool]string{false: "\u2610 ", true: "\u2611 "}[attrBool(item, "checked")])
		}
		if len(kids) > 0 && kids[0]["type"] == "paragraph" {
			w.inline(kidsOf(kids[0]))
			kids = kids[1:]
		}
		err := w.blocks(kids, depth+1)
		w.b.WriteString("</li>")
		if err != nil {
			return err
		}
	}
	w.b.WriteString("</" + tag + ">")
	return nil
}

func isHeaderRow(row map[string]any) bool {
	cells := kidsOf(row)
	for _, c := range cells {
		if c["type"] != "tableHeader" {
			return false
		}
	}
	return len(cells) > 0
}

func (w *htmlWriter) table(n map[string]any, depth int) error {
	rows := kidsOf(n)
	w.b.WriteString("<table>")
	section := ""
	for i, row := range rows {
		want := "tbody"
		if i == 0 && isHeaderRow(row) {
			want = "thead"
		}
		if want != section {
			if section != "" {
				w.b.WriteString("</" + section + ">")
			}
			w.b.WriteString("<" + want + ">")
			section = want
		}
		if err := w.row(row, depth); err != nil {
			return err
		}
	}
	if section != "" {
		w.b.WriteString("</" + section + ">")
	}
	w.b.WriteString("</table>")
	return nil
}

func (w *htmlWriter) row(row map[string]any, depth int) error {
	w.b.WriteString("<tr>")
	for _, cell := range kidsOf(row) {
		tag := map[bool]string{false: "td", true: "th"}[cell["type"] == "tableHeader"]
		w.b.WriteString("<" + tag + spanAttr(cell, "colspan") + spanAttr(cell, "rowspan") + ">")
		err := w.blocks(kidsOf(cell), depth+2)
		w.b.WriteString("</" + tag + ">")
		if err != nil {
			return err
		}
	}
	w.b.WriteString("</tr>")
	return nil
}
