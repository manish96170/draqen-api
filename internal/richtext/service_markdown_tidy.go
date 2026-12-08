package richtext

import "strings"

// tidyParagraph keeps one paragraph one block. A text node may carry line breaks: a blank or whitespace-only line would end the
// paragraph, so an interior blank line becomes a lone backslash (a CommonMark hard break: the text reads back as one paragraph
// with an empty line, "a\n\nb" as a, break, break, b). Trailing blanks before a line end are removed (two would be a hard break),
// and blank lines and hard breaks at the start or end of the block are dropped (CommonMark ignores them or shows a literal "\").
func tidyParagraph(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	edge := func(l string) bool { return l == "" || l == `\` }
	for len(lines) > 0 && edge(lines[0]) {
		lines = lines[1:]
	}
	for len(lines) > 0 && edge(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return ""
	}
	if last := lines[len(lines)-1]; trailingBackslashes(last)%2 == 1 {
		lines[len(lines)-1] = strings.TrimRight(last[:len(last)-1], " \t")
	}
	for i, l := range lines {
		switch n := trailingBackslashes(l); {
		case l == "":
			lines[i] = `\`
		case n >= 3 && n%2 == 1:
			// an escaped backslash right before the hard-break backslash is written as an entity: some parsers (goldmark)
			// read a run of three as plain text
			lines[i] = l[:len(l)-3] + `&#92;\`
		}
	}
	return strings.Join(lines, "\n")
}

func trailingBackslashes(s string) int {
	n := 0
	for strings.HasSuffix(s, strings.Repeat(`\`, n+1)) {
		n++
	}
	return n
}
