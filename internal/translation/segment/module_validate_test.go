package segment

import (
	"errors"
	"strings"
	"testing"
)

func blockOf(t *testing.T, m Mode) Block {
	t.Helper()
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hi "},` +
		`{"type":"text","text":"bold","marks":[{"type":"bold"}]},{"type":"mention","attrs":{"user_id":"u","label":"L"}}]}]}`
	return mustExtract(t, doc, Options{Mode: m}).Blocks[0]
}

var brackets = strings.NewReplacer(`\u27e6`, "\u27e6", `\u27e7`, "\u27e7")

func TestValidateCodes(t *testing.T) {
	cases := []struct{ name, plain, xml, code string }{
		{"ok", "Hola \u27e6r0\u27e7negrita\u27e6/r0\u27e7 \u27e6p1\u27e7", `Hola <r id="r0">negrita</r> <x id="p1"/>`, ""},
		{"moved atom", "\u27e6p1\u27e7 Hola \u27e6r0\u27e7x\u27e6/r0\u27e7", `<x id="p1"/> Hola <r id="r0">x</r>`, ""},
		{"tolerant", "\u27e6 P1 \u27e7\u27e6R0\u27e7x\u27e6/ r0\u27e7", `<x  id="p1" /><r id="r0">x</r>`, ""},
		{"missing atom", "\u27e6r0\u27e7x\u27e6/r0\u27e7", `<r id="r0">x</r>`, CodeMissing},
		{"missing run", "\u27e6p1\u27e7", `<x id="p1"/>`, CodeMissing},
		{"duplicate atom", "\u27e6p1\u27e7\u27e6p1\u27e7\u27e6r0\u27e7\u27e6/r0\u27e7", `<x id="p1"/><x id="p1"/><r id="r0"></r>`, CodeDuplicated},
		{"close first", "\u27e6/r0\u27e7\u27e6r0\u27e7\u27e6p1\u27e7", `</r><r id="r0"><x id="p1"/>`, CodeOrder},
		{"unknown", "\u27e6p1\u27e7\u27e6p9\u27e7\u27e6r0\u27e7\u27e6/r0\u27e7", `<x id="p1"/><x id="p9"/><r id="r0"></r>`, CodeUnknown},
		{"glossary token left", "\u27e6p1\u27e7\u27e6g1\u27e7\u27e6r0\u27e7\u27e6/r0\u27e7", `<x id="p1"/><x id="g1"/><r id="r0"></r>`, CodeUnknown},
		{"kindless", "\u27e6p1\u27e7\u27e6 7 \u27e7\u27e6r0\u27e7\u27e6/r0\u27e7", `<x id="p1"/>\u27e6 7 \u27e7<r id="r0"></r>`, CodeMalformed},
		{"stray bracket", "\u27e6p1\u27e7 \u27e6 \u27e6r0\u27e7\u27e6/r0\u27e7", `<x id="p1"/> \u27e7<r id="r0"></r>`, CodeMalformed},
		{"other mode", "<x id=\"p1\"/>\u27e6r0\u27e7\u27e6/r0\u27e7", "\u27e6p1\u27e7<r id=\"r0\"></r>", CodeMalformed},
	}
	for _, m := range bothModes {
		b := blockOf(t, m)
		for _, c := range cases {
			s := c.plain
			if m == XML {
				s = c.xml
			}
			wantCode(t, b, m, brackets.Replace(s), c.code)
		}
	}
}

func TestValidateOverflow(t *testing.T) {
	b := blockOf(t, Plain)
	err := Validate(b, Plain, strings.Repeat("\u27e6p1\u27e7", MaxScanTokens+1))
	if codeOf(err) != CodeScanLimit {
		t.Fatalf("got %v", err)
	}
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.IDs()) != 1 {
		t.Fatalf("not a ValidationError: %v", err)
	}
	if codeOf(Validate(b, Plain, "\u27e6p99999999999999999999\u27e7\u27e6p1\u27e7\u27e6r0\u27e7\u27e6/r0\u27e7")) != CodeMalformed {
		t.Fatal("overflowing id accepted")
	}
}

func TestProblemsAreBounded(t *testing.T) {
	b := blockOf(t, Plain)
	err := Validate(b, Plain, strings.Repeat("\u27e6p7\u27e7", 5000))
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Problems) > maxProblemsPerText {
		t.Fatalf("problems not bounded: %v", err)
	}
}

func TestNestedRunsAreReportedAtTheOffendingOpen(t *testing.T) {
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"a","marks":[{"type":"bold"}]},` +
		`{"type":"text","text":"b","marks":[{"type":"italic"}]}]}]}`
	b := mustExtract(t, doc, Options{}).Blocks[0]
	err := Validate(b, Plain, "\u27e6r0\u27e7\u27e6r1\u27e7x\u27e6/r1\u27e7\u27e6/r0\u27e7")
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Problems[0] != (Problem{CodeOrder, "r1"}) {
		t.Fatalf("got %v", err)
	}
}
