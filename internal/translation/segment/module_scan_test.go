package segment

import (
	"strconv"
	"testing"
)

type want struct {
	kind Kind
	n    int
	role Role
	ok   bool
}

func TestScanTolerant(t *testing.T) {
	cases := []struct {
		in string
		w  want
	}{
		{"\u27e6p3\u27e7", want{'p', 3, Atom, true}},
		{"\u27e6 p 7 \u27e7", want{'p', 7, Atom, true}},
		{"\u27e6\n g\t1 \u27e7", want{'g', 1, Atom, true}},
		{"\u27e6r2\u27e7", want{'r', 2, Open, true}},
		{"\u27e6/ r2\u27e7", want{'r', 2, Close, true}},
		{"\u27e6 / r 2 \u27e7", want{'r', 2, Close, true}},
		{"\u27e6p007\u27e7", want{'p', 7, Atom, true}},
		{"\u27e6/g1\u27e7", want{'g', 1, Close, false}},
		{`<x id="p3"/>`, want{'p', 3, Atom, true}},
		{`<x  id="g1" />`, want{'g', 1, Atom, true}},
		{`<x id="g1">`, want{'g', 1, Atom, true}},
		{`<r id="r2">`, want{'r', 2, Open, true}},
		{"</r>", want{'r', -1, Close, true}},
		{"\u27e6p99999999999999999999\u27e7", want{'p', -1, Atom, false}},
	}
	for _, c := range cases {
		got := mustScan(t, "x"+c.in+"y")
		if len(got) != 1 {
			t.Errorf("Scan(%q) = %d tokens, want 1", c.in, len(got))
			continue
		}
		g := got[0]
		if g.Kind != c.w.kind || g.N != c.w.n || g.Role != c.w.role || g.Valid != c.w.ok ||
			g.Start != 1 || g.End != 1+len(c.in) {
			t.Errorf("Scan(%q) = %+v, want %+v", c.in, g, c.w)
		}
	}
}

// Pins the literal reading of the F24 8.4 pattern: a kind letter is required,
// so a kindless id is not a token (fail closed: Restore then sees it missing).
func TestScanNotTokens(t *testing.T) {
	for _, in := range []string{
		"\u27e6p\u0663\u27e7", "\u27e6p\u00a03\u27e7",
		"\u27e6p3", "p3\u27e7", "\u27e6x3\u27e7", `<x id="r1"/>`, `<x id="p3`, `<X id="p3"/>`, `<r id="r2"/>`, "\u27e6\u27e7",
		`<x id="p"/>`, "\u27e6p-3\u27e7",
	} {
		if got := mustScan(t, in); len(got) != 0 {
			t.Errorf("Scan(%q) = %+v, want none", in, got)
		}
	}
}

func TestTokenID(t *testing.T) {
	got := mustScan(t, "\u27e6p007\u27e7</r>")
	if got[0].ID() != "p7" || got[1].ID() != "r" {
		t.Errorf("ids = %q %q", got[0].ID(), got[1].ID())
	}
}

func FuzzScan(f *testing.F) {
	for _, s := range []string{"\u27e6p1\u27e7", "\u27e6/ r2\u27e7", `<x id="g1"/>`, "</r>", "\u27e6p" + strconv.Itoa(1<<30) + "\u27e7", "\u27e6\u27e6p1\u27e7\u27e7", "<<x id=\"p1\"/>"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		prev := 0
		ts, err := Scan(s)
		if err != nil {
			return
		}
		for _, tk := range ts {
			if tk.Start < prev || tk.End <= tk.Start || tk.End > len(s) {
				t.Fatalf("bad span %+v in %q", tk, s)
			}
			prev = tk.End
		}
	})
}

func mustScan(t testing.TB, s string) []Token {
	t.Helper()
	ts, err := Scan(s)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}
