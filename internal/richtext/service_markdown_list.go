package richtext

import (
	"strconv"
	"strings"
)

func (c *mdCtx) list(n map[string]any, typ string, depth int, flip bool) ([]string, error) {
	var out []string
	start := 1
	if typ == "orderedList" && attrInt(n, "start") > 0 {
		start = attrInt(n, "start")
	}
	for i, item := range kidsOf(n) {
		sub, err := c.blocksIn(kidsOf(item), depth+1, true)
		if err != nil {
			return nil, err
		}
		marker := "- "
		switch {
		case typ == "orderedList":
			marker = strconv.Itoa(start+i) + map[bool]string{false: ". ", true: ") "}[flip]
		case flip:
			marker = "* "
		}
		if typ == "taskList" && !c.emptyFirst(item) {
			sub = taskMark(sub, attrBool(item, "checked"))
		}
		indent := strings.Repeat(" ", len(marker))
		if marker == "- " && len(sub) > 0 && sub[0] == "---" {
			// "- ---" is a thematic break, not an item that holds one
			out = append(out, strings.TrimRight(marker, " "))
			out = append(out, prefixLines(sub, indent, indent)...)
			continue
		}
		out = append(out, prefixLines(append([]string(nil), orEmpty(sub)...), marker, indent)...)
	}
	return out, nil
}

func orEmpty(l []string) []string {
	if len(l) == 0 {
		return []string{""}
	}
	return l
}

func taskMark(sub []string, checked bool) []string {
	box := "[ ] "
	if checked {
		box = "[x] "
	}
	sub = orEmpty(sub)
	return append([]string{box + sub[0]}, sub[1:]...)
}

// emptyFirst reports an item without text in its first paragraph: GFM needs text after the box, so such a task item is
// written as a plain bullet.
func (c *mdCtx) emptyFirst(item map[string]any) bool {
	kids := kidsOf(item)
	return len(kids) > 0 && blankPara(kids[0])
}

func blankPara(n map[string]any) bool {
	if n["type"] != "paragraph" {
		return false
	}
	for _, k := range kidsOf(n) {
		if s, _ := k["text"].(string); k["type"] != "hardBreak" && (k["type"] != "text" || strings.TrimSpace(s) != "") {
			return false
		}
	}
	return true
}

// needsBlank reports a list that cannot interrupt a paragraph: an ordered list not starting at 1, or one whose first item is
// empty or starts with a thematic break.
func (c *mdCtx) needsBlank(n map[string]any) bool {
	items := kidsOf(n)
	if n["type"] == "orderedList" && attrInt(n, "start") > 1 {
		return true
	}
	if len(items) == 0 {
		return false
	}
	for _, k := range kidsOf(items[0]) {
		if !blankPara(k) {
			return k["type"] == "horizontalRule" // written as "-" and an indented "---"
		}
	}
	return true
}
