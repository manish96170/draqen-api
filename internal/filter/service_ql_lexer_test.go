package filter

import (
	"fmt"
	"strings"
	"testing"
)

func lexDump(src string) string {
	toks, _ := lex(src)
	var out []string
	names := map[tokKind]string{tLParen: "LPAREN", tRParen: "RPAREN", tComma: "COMMA", tOp: "OP", tWord: "WORD", tPhrase: "PHRASE", tNeg: "NEG", tOrSym: "OR", tAndSym: "AND", tErr: "ERR"}
	for _, t := range toks {
		if t.kind != tEOF {
			out = append(out, fmt.Sprintf("%s(%s)", names[t.kind], t.s))
		}
	}
	return strings.Join(out, " ")
}

// Every token of conformance/query/tokens.json, plus the keyword symbols.
func TestQLLexerTokens(t *testing.T) {
	for src, want := range map[string]string{
		`(`: `LPAREN(()`, `)`: `RPAREN())`, `a,b`: `WORD(a) COMMA(,) WORD(b)`, `@alice`: `WORD(@alice)`, `-x`: `NEG(-) WORD(x)`,
		`a:b`: `WORD(a) OP(:) WORD(b)`, `a=b`: `WORD(a) OP(=) WORD(b)`, `a!=b`: `WORD(a) OP(!=) WORD(b)`, `a!:b`: `WORD(a) OP(!:) WORD(b)`,
		`a<b`: `WORD(a) OP(<) WORD(b)`, `a<=b`: `WORD(a) OP(<=) WORD(b)`, `a>b`: `WORD(a) OP(>) WORD(b)`, `a>=b`: `WORD(a) OP(>=) WORD(b)`,
		`"a b"`: `PHRASE("a b")`, `"a\"b\\"`: `PHRASE("a\"b\\")`, `a_b-c.d/e#f*g+h`: `WORD(a_b-c.d/e#f*g+h)`, `é😀`: `WORD(é)` + ` ERR(😀)`,
		`a || b`: `WORD(a) OR(||) WORD(b)`, `a&&b`: `WORD(a) AND(&&) WORD(b)`, "a\tb\nc": `WORD(a) WORD(b) WORD(c)`,
		`created<-2w`: `WORD(created) OP(<) WORD(-2w)`, `a:-1,-2`: `WORD(a) OP(:) WORD(-1) COMMA(,) WORD(-2)`, `x -y`: `WORD(x) NEG(-) WORD(y)`,
		`due:"2026-01-02T10:00:00Z"`: `WORD(due) OP(:) PHRASE("2026-01-02T10:00:00Z")`, ``: ``,
	} {
		if got := lexDump(src); got != want {
			t.Errorf("%q: got %s, want %s", src, got, want)
		}
	}
}

func TestQLLexerDiagnostics(t *testing.T) {
	for src, want := range map[string]string{
		`"abc`: `ql.unterminated_string 0-4`, `a "b\q" c`: `ql.unexpected_token 4-5`, `a ~ b`: `ql.unexpected_token 2-3`,
	} {
		_, ds := lex(src)
		if len(ds) == 0 || fmt.Sprintf("%s %d-%d", ds[0].Code, ds[0].Start, ds[0].End) != want {
			t.Errorf("%q: got %v, want %s", src, ds, want)
		}
	}
}

func TestQLLexerOffsetsAreUTF16(t *testing.T) {
	r := Parse(EntityIssue, `😀 nope:x`, ParseOpts{})
	if len(r.Diagnostics) != 2 || r.Diagnostics[0].End != 2 || r.Diagnostics[1].Start != 3 || r.Diagnostics[1].End != 7 {
		t.Fatalf("surrogate pair counts as two units: %+v", r.Diagnostics)
	}
}
