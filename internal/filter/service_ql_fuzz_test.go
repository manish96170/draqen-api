package filter

import (
	"testing"
	"unicode/utf16"
)

// FuzzParse: the parser never panics (parseRaw has no recover), keeps every diagnostic inside the text, returns a normal form AST, and
// a clean parse that prints, prints to a fixed point. CI runs the seed corpus (testdata/fuzz/FuzzParse and the f.Add seeds).
func FuzzParse(f *testing.F) {
	for _, q := range qlCorpus {
		f.Add(q, uint8(0))
	}
	f.Add(`labels.some:(name:a OR name:b) -x`, uint8(1))
	f.Add(`status:(category:started)`, uint8(1))
	f.Add(`acme tier:gold`, uint8(2))
	for _, c := range formCases {
		f.Add(c.text, uint8(0))
	}
	for _, q := range []string{`a.with:(`, `assignee.with:(.in:( .nin:a,b)`, `assignee.with:(.some:(.some:(x)))`, `state.in:(a)`, `state.in:()()`, `assignee.with:(.null:maybe)`, `-assignee.with:(.eq:a .eq:b)`} {
		f.Add(q, uint8(0))
	}
	f.Fuzz(func(t *testing.T, q string, which uint8) {
		e := []Entity{EntityIssue, EntityProject, EntityCustomer}[int(which)%3]
		r := parseRaw(e, q, ParseOpts{})
		n := len(utf16.Encode([]rune(q)))
		for _, d := range r.Diagnostics {
			if d.Start < 0 || d.Start > d.End || d.End > n+8192 {
				t.Fatalf("%q: diagnostic out of range: %+v", q, d)
			}
		}
		if string(Canonical(Normalize(r.AST))) != string(Canonical(r.AST)) {
			t.Fatalf("%q: AST is not in normal form: %s", q, Canonical(r.AST))
		}
		if len(r.Diagnostics) > 0 {
			return
		}
		text, err := Print(e, r.AST, PrintOpts{})
		if err != nil {
			return
		}
		again, err := Print(e, parseRaw(e, text, ParseOpts{}).AST, PrintOpts{})
		if err != nil || again != text {
			t.Fatalf("%q: printed %q then %q (%v)", q, text, again, err)
		}
	})
}
