package main

import (
	"os"
	"strings"
	"testing"
)

func TestBadFormats(t *testing.T) {
	ok, err := os.ReadFile("testdata/events.merged.yaml")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(ok), "\n")
	find := func(prefix string) int {
		for i, l := range lines {
			if strings.HasPrefix(l, prefix) {
				return i
			}
		}
		t.Fatalf("fixture has no line %q", prefix)
		return 0
	}
	mut := func(i int, repl string) []byte {
		c := append([]string(nil), lines...)
		if repl == "\x00" {
			c = append(c[:i], c[i+1:]...)
		} else {
			c[i] = repl
		}
		return []byte(strings.Join(c, "\n"))
	}
	store, dup := find("    store:"), find("  - type:")
	cases := []struct {
		name string
		src  []byte
		line int
		msg  string
	}{
		{"unknown column", mut(store, "    stor: \"IE\""), store + 1, "unknown column"},
		{"not a string", mut(store, "    store: 7"), store + 1, "not a JSON string"},
		{"bad json", mut(store, "    store: \"IE"), store + 1, "not a JSON string"},
		{"stray line", mut(store, "   ???"), store + 1, "unknown line format"},
		{"missing column", mut(store, "\x00"), dup + 1, "missing column store"},
		{"duplicate type", append(append([]byte(nil), ok...), []byte(strings.Join(lines[dup:store+1], "\n")+"\n")...), 0, "duplicate event"},
	}
	for _, c := range cases {
		_, err := parseEvents("events.merged.yaml", c.src)
		if err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.msg)
			continue
		}
		if pe := err.(*parseError); c.line != 0 && pe.Line != c.line {
			t.Errorf("%s: line = %d, want %d (%v)", c.name, pe.Line, c.line, err)
		}
		if !strings.HasPrefix(err.Error(), "events.merged.yaml:") {
			t.Errorf("%s: error lacks file:line prefix: %v", c.name, err)
		}
	}
}

func TestParseSorted(t *testing.T) {
	src, _ := os.ReadFile("testdata/events.merged.yaml")
	ev, err := parseEvents("f", src)
	if err != nil || len(ev) != 4 || ev[0].Type != "erasure.completed" || ev[3].Type != "system.migration_applied" {
		t.Fatalf("got %v, %v", ev, err)
	}
}
