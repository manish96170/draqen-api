package main

import "strings"

// countCode returns the number of non-blank, non-comment-only lines.
func countCode(src string) int {
	n := 0
	inBlock := false
	for _, line := range strings.Split(src, "\n") {
		t := strings.TrimSpace(line)
		if inBlock {
			if i := strings.Index(t, "*/"); i >= 0 {
				inBlock = false
				t = strings.TrimSpace(t[i+2:])
			} else {
				continue
			}
		}
		if t == "" || strings.HasPrefix(t, "//") {
			continue
		}
		if strings.HasPrefix(t, "/*") {
			if i := strings.Index(t, "*/"); i >= 0 {
				if strings.TrimSpace(t[i+2:]) == "" {
					continue
				}
			} else {
				inBlock = true
				continue
			}
		}
		n++
	}
	return n
}
