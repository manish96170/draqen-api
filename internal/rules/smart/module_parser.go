package smart

import (
	"strconv"
	"unicode/utf8"
)

type parser struct {
	toks []token
	i    int
}

func (p *parser) peek() token { return p.toks[p.i] }
func (p *parser) next() token {
	t := p.toks[p.i]
	if t.kind != tEOF {
		p.i++
	}
	return t
}

// Parse turns a template into parts. It rejects syntax errors, unknown filters, bad filter arguments and every
// limit (8 KB, 100 expressions, 8 filters per expression, 16 path segments).
func Parse(src string) (*Template, error) {
	if len(src) > MaxTemplateBytes {
		return nil, errAt(CodeLimit, 0, "template longer than %d bytes", MaxTemplateBytes)
	}
	if !utf8.ValidString(src) {
		return nil, errAt(CodeSyntax, 0, "template is not valid UTF-8")
	}
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	t := &Template{Hash: hashOf(src)}
	exprs := 0
	for {
		tk := p.next()
		switch tk.kind {
		case tEOF:
			return t, nil
		case tText, tEscaped:
			t.addText(tk.text)
		case tOpen:
			if exprs++; exprs > MaxExprs {
				return nil, errAt(CodeLimit, tk.pos, "more than %d expressions", MaxExprs)
			}
			e, err := p.parseExpr(tk)
			if err != nil {
				return nil, err
			}
			t.Parts = append(t.Parts, Part{Expr: e})
		default:
			return nil, errAt(CodeSyntax, tk.pos, "unexpected token %q", tk.text)
		}
	}
}

func (t *Template) addText(s string) {
	if n := len(t.Parts); n > 0 && t.Parts[n-1].Expr == nil {
		t.Parts[n-1].Text += s
		return
	}
	t.Parts = append(t.Parts, Part{Text: s})
}

func (p *parser) expect(k tokKind, what string) (token, error) {
	t := p.next()
	if t.kind != k {
		return t, errAt(CodeSyntax, t.pos, "expected %s", what)
	}
	return t, nil
}

func parseIndex(t token) (int, error) {
	digits := t.text
	if len(digits) == 0 || len(digits) > MaxIndexDigits {
		return 0, errAt(CodeSyntax, t.pos, "index must have 1 to %d digits", MaxIndexDigits)
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n < 0 {
		return 0, errAt(CodeSyntax, t.pos, "index must be a non-negative integer")
	}
	return n, nil
}
