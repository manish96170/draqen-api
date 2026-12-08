package richtext

import (
	"fmt"
	"strings"
)

// docSig is the structure and text a faithful Markdown rendering must read back as (see parseSig). Empty paragraphs vanish, a
// table cell is the flattened text of its blocks, and a link, emphasis or code mark leaves only its text.
func docSig(n map[string]any) string {
	var b strings.Builder
	for _, k := range kidsOf(n) {
		b.WriteString(blockSig(k))
	}
	return b.String()
}

func blockSig(n map[string]any) string {
	switch n["type"] {
	case "paragraph":
		if t := norm(inlSig(n)); t != "" {
			return "P(" + t + ")"
		}
	case "heading":
		return fmt.Sprintf("H%d(%s)", attrInt(n, "level"), norm(inlSig(n)))
	case "bulletList", "taskList":
		return "UL[" + itemsSig(n) + "]"
	case "orderedList":
		return fmt.Sprintf("OL%d[%s]", max(attrInt(n, "start"), 1), itemsSig(n))
	case "blockquote":
		return "BQ[" + docSig(n) + "]"
	case "horizontalRule":
		return "HR"
	case "codeBlock":
		return "CODE(" + codeNorm(textOfKids(n)) + ")"
	case "table":
		return tableSig(n)
	}
	return ""
}

func itemsSig(list map[string]any) string {
	var b strings.Builder
	for _, it := range kidsOf(list) {
		b.WriteString("LI[")
		for i, k := range kidsOf(it) {
			if i == 0 && it["type"] == "taskItem" && norm(inlSig(k)) != "" {
				box := map[bool]string{false: "[ ] ", true: "[x] "}[attrBool(it, "checked")]
				b.WriteString("P(" + norm(box+inlSig(k)) + ")")
				continue
			}
			b.WriteString(blockSig(k))
		}
		b.WriteString("]")
	}
	return b.String()
}

func tableSig(n map[string]any) string {
	var b strings.Builder
	for _, row := range kidsOf(n) {
		b.WriteString("R[")
		for _, cell := range kidsOf(row) {
			var parts []string
			for _, k := range kidsOf(cell) {
				parts = append(parts, inlSig(k))
			}
			b.WriteString("C(" + norm(strings.Join(parts, " ")) + ")")
		}
		b.WriteString("]")
	}
	return "T[" + b.String() + "]"
}

func inlSig(n map[string]any) string {
	var b strings.Builder
	for _, k := range kidsOf(n) {
		switch k["type"] {
		case "text":
			s, _ := k["text"].(string)
			b.WriteString(cleanText(s))
		case "hardBreak":
			b.WriteString("\n")
		case "mention":
			b.WriteString("@user")
		case "emoji":
			b.WriteString(":" + attrStr(k, "shortcode") + ":")
		}
	}
	return b.String()
}
