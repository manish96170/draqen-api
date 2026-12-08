package richtext

import "strings"

// table renders a GFM table. GFM has no cell spans and no block content in cells: a colspan adds empty cells, a rowspan is
// dropped, and the blocks of a cell are flattened to one line. The first row is the header row (GFM requires one).
func (c *mdCtx) table(n map[string]any, depth int) ([]string, error) {
	if depth+1 > maxRenderDepth {
		return nil, bad("doc", codeTooDeep)
	}
	var rows [][]string
	width := 0
	for _, row := range kidsOf(n) {
		var cells []string
		for _, cell := range kidsOf(row) {
			cells = append(cells, c.cellText(cell, depth+2))
			for i := 1; i < attrInt(cell, "colspan"); i++ {
				cells = append(cells, "")
			}
		}
		rows, width = append(rows, cells), max(width, len(cells))
	}
	out := make([]string, 0, len(rows)+1)
	for i, cells := range rows {
		for len(cells) < width {
			cells = append(cells, "")
		}
		out = append(out, "| "+strings.Join(cells, " | ")+" |")
		if i == 0 {
			out = append(out, "|"+strings.Repeat(" --- |", width))
		}
	}
	return out, nil
}

func (c *mdCtx) cellText(cell map[string]any, depth int) string {
	var parts []string
	var walk func(kids []map[string]any, d int)
	walk = func(kids []map[string]any, d int) {
		for _, k := range kids {
			typ, _ := k["type"].(string)
			switch {
			case d > maxRenderDepth:
			case typ == "paragraph" || typ == "heading":
				parts = append(parts, c.inline(kidsOf(k), true, true))
			case typ == "codeBlock":
				parts = append(parts, codeSpan(textOfKids(k), true))
			case typ == "image":
				md, _ := c.image(k)
				parts = append(parts, md)
			default:
				walk(kidsOf(k), d+1)
			}
		}
	}
	walk(kidsOf(cell), depth)
	return strings.TrimSpace(strings.Join(nonEmpty(parts), " "))
}

func nonEmpty(in []string) []string {
	out := in[:0]
	for _, s := range in {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}
