package main

import (
	"sort"
	"strings"
)

func indexWord(t tokens, w string) int {
	for i := range t {
		if word(t, i) == w {
			return i
		}
	}
	return -1
}

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func diff(a, b map[string]bool) []string {
	var out []string
	for _, k := range sortedKeys(a) {
		if !b[k] {
			out = append(out, k)
		}
	}
	return out
}

func short(t string) string { return strings.TrimPrefix(t, "public.") }
