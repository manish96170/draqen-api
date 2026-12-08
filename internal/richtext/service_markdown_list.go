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
		if typ == "taskList" {
			sub = taskMark(sub, attrBool(item, "checked"))
		}
		out = append(out, prefixLines(append([]string(nil), orEmpty(sub)...), marker, strings.Repeat(" ", len(marker)))...)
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
