package segment

import (
	"strings"
	"testing"
)

func protectedOf(s string, o Options) []string {
	var out []string
	spans, err := protectedSpans(s, o)
	if err != nil {
		panic(err)
	}
	for _, sp := range spans {
		out = append(out, s[sp.s:sp.e])
	}
	return out
}

func TestProtectedSpans(t *testing.T) {
	o := Options{TeamKeys: map[string]struct{}{"DQ": {}, "OPS": {}}}
	cases := map[string][]string{
		"see https://a.example/x?y=1&z=2.":                      {"https://a.example/x?y=1&z=2"},
		"(www.example.com/a_(b))":                               {"www.example.com/a_(b)"},
		"（https://a.example/日本語）":                               {"https://a.example/日本語"},
		"mailto:a@b.example, x":                                 {"mailto:a@b.example"},
		"write to first.last+tag@sub.corp.example.":             {"first.last+tag@sub.corp.example"},
		"DQ-12, OPS-7 ABC-9 XDQ-1 DQ-12x DQ-1234567890":         {"DQ-12", "OPS-7"},
		"ping @ana_b. and #dev-ops now":                         {"@ana_b", "#dev-ops"},
		"C# and a#b and 10:30:45 and :tada:":                    {":tada:"},
		"x \u27e6p1\u27e7 y":                                    {"\u27e6", "\u27e7"},
		`<x id="p1"/> <r id="r2"> </r>`:                         {`<x id="p1"/>`, `<r id="r2">`, `</r>`},
		"see https://example.com/путь/x now":                    {"https://example.com/путь/x"},
		"https://例え.jp/日本語/ページ。次の文":                             {"https://例え.jp/日本語/ページ"},
		"https://a.example/مسار/ملف عربي":                       {"https://a.example/مسار/ملف"},
		"go https://münchen.de/straße, ok":                      {"https://münchen.de/straße"},
		"https://x.example/🎉/party! yes":                        {"https://x.example/🎉/party"},
		"https://a.com/x|y z":                                   {"https://a.com/x"},
		"https://a.com/a b\u3000https://b.com/ü\u00a0c":         {"https://a.com/a", "https://b.com/ü"},
		"jürgen@exämple.com and 李雷@例え.jp.":                      {"jürgen@exämple.com", "李雷@例え.jp"},
		"hi @José, @Jose\u0301 and @иван_1. #café #日本語 #дом-2-": {"@José", "@Jose\u0301", "@иван_1", "#café", "#日本語", "#дом-2"},
		"e\u0301DQ-12 e\u0301@a":                                {},
		"plain words only":                                      nil,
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

func TestTooManyMatchesIsRefusedBeforeBuilding(t *testing.T) {
	_, err := protectedSpans(strings.Repeat("@a ", MaxScanTokens+1), Options{})
	if code(err) != CodeTooLarge {
		t.Fatalf("got %v", err)
	}
	if _, err := protectedSpans(strings.Repeat("@a ", MaxScanTokens), Options{}); err != nil {
		t.Fatalf("exactly the limit must pass: %v", err)
	}
}
