package segment

import "testing"

func protectedOf(s string, o Options) []string {
	var out []string
	for _, sp := range protectedSpans(s, o) {
		out = append(out, s[sp.s:sp.e])
	}
	return out
}

func TestProtectedSpans(t *testing.T) {
	o := Options{TeamKeys: map[string]struct{}{"DQ": {}, "OPS": {}}}
	cases := map[string][]string{
		"see https://a.example/x?y=1&z=2.":              {"https://a.example/x?y=1&z=2"},
		"(www.example.com/a_(b))":                       {"www.example.com/a_(b)"},
		"（https://a.example/日本語）":                       {"https://a.example/"},
		"mailto:a@b.example, x":                         {"mailto:a@b.example"},
		"write to first.last+tag@sub.corp.example.":     {"first.last+tag@sub.corp.example"},
		"DQ-12, OPS-7 ABC-9 XDQ-1 DQ-12x DQ-1234567890": {"DQ-12", "OPS-7"},
		"ping @ana_b. and #dev-ops now":                 {"@ana_b", "#dev-ops"},
		"C# and a#b and 10:30:45 and :tada:":            {":tada:"},
		"x \u27e6p1\u27e7 y":                            {"\u27e6", "\u27e7"},
		`<x id="p1"/> <r id="r2"> </r>`:                 {`<x id="p1"/>`, `<r id="r2">`, `</r>`},
		"plain words only":                              nil,
	}
	for in, want := range cases {
		got := protectedOf(in, o)
		if len(got) != len(want) {
			t.Errorf("%q: got %q, want %q", in, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%q: got %q, want %q", in, got, want)
			}
		}
	}
}

func TestNoTeamKeysProtectsNoIssueKey(t *testing.T) {
	if got := protectedOf("DQ-12", Options{}); got != nil {
		t.Fatalf("%q", got)
	}
}

// A hostile text built from token fragments never forges a token or fails extraction.
func TestTokenForgeryIsAtomised(t *testing.T) {
	for _, m := range bothModes {
		for _, s := range []string{"\u27e6p0\u27e7", "\u27e6 /r0 \u27e7", "\u27e6\u27e6p0\u27e7\u27e7", `<r id="r0">x</r>`, `<x id="g1"/>`, "&lt;x id=\"p0\"/&gt;", "&amp;amp;"} {
			b, err := ExtractText(s, Options{Mode: m})
			if err != nil {
				t.Fatalf("%q: %v", s, err)
			}
			if err := Validate(b, m, b.Source); err != nil {
				t.Fatalf("%q: own source invalid: %v", s, err)
			}
		}
	}
}
