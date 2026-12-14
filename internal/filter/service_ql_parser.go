package filter

// ParseOpts configures Parse. Viewer nil parses against the whole registry (the client parity mode); with a viewer, fields the viewer
// may not use are ql.field_forbidden like Validate says. Custom resolves custom_fields.<key> (defaults to Viewer.Custom).
type ParseOpts struct {
	Viewer *Ctx
	Custom CustomFields
}

// ParseResult is the best partial AST (normal form) plus every finding. Warnings never block the AST.
type ParseResult struct {
	AST         AST
	Diagnostics []Diag
	Warnings    []Diag
}

type parser struct {
	src    string
	toks   []token
	i      int
	depth  int
	terms  int
	stop   bool
	opts   ParseOpts
	diags  []Diag
	warns  []Diag
	negate negator
}

// Parse reads a query (language ql:1, F07 8.4) for entity e. It is error tolerant and never panics: an internal failure becomes a
// diagnostic and an empty AST.
func Parse(e Entity, text string, o ParseOpts) (res ParseResult) {
	defer func() {
		if r := recover(); r != nil {
			res = ParseResult{AST: AST{}, Diagnostics: []Diag{qdiag(QLUnexpectedToken, 0, 0, "the query could not be read")}}
		}
	}()
	return parseRaw(e, text, o)
}

func parseRaw(e Entity, text string, o ParseOpts) ParseResult {
	if !e.Valid() {
		return ParseResult{AST: AST{}, Diagnostics: []Diag{{Code: CodeBadValue, Message: "unknown entity type"}}}
	}
	var long []Diag
	orig := text
	if len(text) > MaxQueryLength {
		cut := MaxQueryLength
		for cut > 0 && text[cut]&0xC0 == 0x80 {
			cut--
		}
		long = append(long, qdiag(QLTooComplex, cut, len(text), "the query is longer than 8192 bytes", "max", "8192"))
		text = text[:cut]
	}
	toks, lerr := lex(text)
	p := &parser{src: text, toks: toks, opts: o, diags: append(long, lerr...)}
	p.negate = negator{diags: &p.diags}
	root := p.parseTop(entityScope(e, o))
	return ParseResult{AST: Normalize(build(root)), Diagnostics: finish(orig, p.diags), Warnings: finish(orig, p.warns)}
}

func (p *parser) peek() token { return p.toks[p.i] }
func (p *parser) next() token {
	t := p.toks[p.i]
	if t.kind != tEOF {
		p.i++
	}
	return t
}

// adj reports whether b starts exactly where a ends.
func adj(a, b token) bool { return a.end == b.start }

func (p *parser) parseTop(sc qscope) *qnode {
	var parts []*qnode
	for p.peek().kind != tEOF {
		if p.peek().kind == tRParen {
			t := p.next()
			p.diags = append(p.diags, qdiag(QLUnbalancedParen, t.start, t.end, "unmatched )").withHint("remove the ) or add a matching ("))
			continue
		}
		before := p.i
		parts = append(parts, p.parseOr(sc))
		if p.i == before {
			p.next()
		}
	}
	return mkList(kAnd, parts)
}

func (p *parser) isKw(t token, words ...string) bool {
	if t.kind != tWord {
		return false
	}
	for _, w := range words {
		if t.s == w {
			return true
		}
	}
	return false
}

// isOr and isAnd recognise the keywords between terms; a word directly followed by an operator is a field name, not a keyword.
func (p *parser) isOr(i int) bool {
	t := p.toks[i]
	return t.kind == tOrSym || p.isKw(t, "OR", "or") && !p.opAfter(i)
}

func (p *parser) isAnd(i int) bool {
	t := p.toks[i]
	return t.kind == tAndSym || p.isKw(t, "AND", "and") && !p.opAfter(i)
}

func (p *parser) opAfter(i int) bool {
	return i+1 < len(p.toks) && p.toks[i+1].kind == tOp && adj(p.toks[i], p.toks[i+1])
}

func (p *parser) endOfTerms() bool { k := p.peek().kind; return k == tEOF || k == tRParen }

// spaceBefore reports a missing separator before t (F07 8.4.1: explicit or/and need ws on both sides, implicit AND needs ws1). A
// directly preceding "(" is the one allowed adjacency. The same code as any other token error is used (no new vocabulary): args.reason
// tells the editor it is spacing.
func (p *parser) spaceBefore(t token) {
	if p.i == 0 {
		return
	}
	if prev := p.toks[p.i-1]; prev.kind != tLParen && prev.end == t.start {
		p.diags = append(p.diags, qdiag(QLUnexpectedToken, t.start, t.start+1, "whitespace is required between terms and around OR and AND", "token", t.s, "reason", "whitespace").withHint("put a space before "+t.s))
	}
}

func (p *parser) parseOr(sc qscope) *qnode {
	var alts []*qnode
	p.skipOrs("OR needs a term on both sides")
	for !p.endOfTerms() {
		alts = append(alts, p.parseAnd(sc))
		if !p.isOr(p.i) {
			break
		}
		p.spaceBefore(p.peek())
		t := p.next()
		if p.endOfTerms() {
			p.diags = append(p.diags, qdiag(QLUnexpectedToken, t.start, t.end, "OR needs a term on both sides", "token", t.s))
			break
		}
		p.skipOrs("OR needs a term on both sides")
	}
	return mkList(kOr, alts)
}

func (p *parser) skipOrs(msg string) {
	for p.isOr(p.i) {
		p.spaceBefore(p.peek())
		t := p.next()
		p.diags = append(p.diags, qdiag(QLUnexpectedToken, t.start, t.end, msg, "token", t.s))
	}
}

func (p *parser) parseAnd(sc qscope) *qnode {
	var parts []*qnode
	for !p.endOfTerms() && !p.isOr(p.i) {
		if p.isAnd(p.i) {
			p.spaceBefore(p.peek())
			t := p.next()
			if p.endOfTerms() || p.isOr(p.i) || len(parts) == 0 {
				p.diags = append(p.diags, qdiag(QLUnexpectedToken, t.start, t.end, "AND needs a term on both sides", "token", t.s))
			}
			continue
		}
		before := p.i
		p.spaceBefore(p.peek())
		parts = append(parts, p.unary(sc))
		if p.i == before {
			p.next()
		}
	}
	return mkList(kAnd, parts)
}
