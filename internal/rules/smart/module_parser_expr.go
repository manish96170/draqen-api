package smart

import "strconv"

func (p *parser) parseExpr(open token) (*Expr, error) {
	e := &Expr{Pos: open.pos}
	first, err := p.expect(tIdent, "a namespace name")
	if err != nil {
		return nil, err
	}
	e.Path = []Seg{{Name: first.text}}
	if e.Path, err = p.parsePath(e.Path, first.end); err != nil {
		return nil, err
	}
	for p.peek().kind == tPipe {
		p.next()
		f, err := p.parseFilter()
		if err != nil {
			return nil, err
		}
		if e.Filters = append(e.Filters, f); len(e.Filters) > MaxFilters {
			return nil, errAt(CodeLimit, open.pos, "more than %d filters in one expression", MaxFilters)
		}
	}
	if _, err := p.expect(tClose, "}} or |"); err != nil {
		return nil, err
	}
	return e, nil
}

func (p *parser) parsePath(path []Seg, prevEnd int) ([]Seg, error) {
	for {
		t := p.peek()
		if t.kind != tDot && t.kind != tLBrack {
			return path, nil
		}
		if t.pos != prevEnd {
			return nil, errAt(CodeSyntax, t.pos, "no spaces inside a path")
		}
		p.next()
		var seg Seg
		var err error
		if t.kind == tDot {
			seg, prevEnd, err = p.pathName(t)
		} else {
			seg, prevEnd, err = p.pathIndex(t)
		}
		if err != nil {
			return nil, err
		}
		if path = append(path, seg); len(path) > MaxPathSegs {
			return nil, errAt(CodeLimit, t.pos, "path longer than %d segments", MaxPathSegs)
		}
	}
}

func (p *parser) pathName(dot token) (Seg, int, error) {
	id := p.next()
	if id.kind != tIdent || id.pos != dot.end {
		return Seg{}, 0, errAt(CodeSyntax, dot.pos, "a name must follow . without spaces")
	}
	return Seg{Name: id.text}, id.end, nil
}

func (p *parser) pathIndex(open token) (Seg, int, error) {
	num := p.next()
	if num.kind != tNumber || num.pos != open.end {
		return Seg{}, 0, errAt(CodeSyntax, open.pos, "an index is [digits] without spaces")
	}
	n, err := parseIndex(num)
	if err != nil {
		return Seg{}, 0, err
	}
	if cl := p.next(); cl.kind != tRBrack || cl.pos != num.end {
		return Seg{}, 0, errAt(CodeSyntax, cl.pos, "expected ]")
	}
	return Seg{Index: n, IsIndex: true}, num.end + 1, nil
}

func (p *parser) parseFilter() (Filter, error) {
	name, err := p.expect(tIdent, "a filter name")
	if err != nil {
		return Filter{}, err
	}
	spec, ok := filterTable[name.text]
	if !ok {
		return Filter{}, errAt(CodeUnknownFilter, name.pos, "unknown filter %q", name.text)
	}
	f := Filter{Name: name.text, spec: spec}
	prev := name
	for p.peek().kind == tColon && p.peek().pos == prev.end {
		colon := p.next()
		a := p.next()
		if a.pos != colon.end {
			return Filter{}, errAt(CodeSyntax, a.pos, "no spaces around : in a filter")
		}
		arg, err := toArg(a)
		if err != nil {
			return Filter{}, err
		}
		f.Args, prev = append(f.Args, arg), a
	}
	if len(f.Args) < spec.min || len(f.Args) > spec.max {
		return Filter{}, errAt(CodeSyntax, name.pos, "filter %s takes %d to %d arguments", name.text, spec.min, spec.max)
	}
	if spec.prep != nil {
		if f.prep, err = spec.prep(f.Args); err != nil {
			return Filter{}, errAt(CodeSyntax, name.pos, "filter %s: %v", name.text, err)
		}
	}
	return f, nil
}

func toArg(t token) (Arg, error) {
	switch {
	case t.kind == tString:
		return Arg{Kind: ArgString, Str: t.text}, nil
	case t.kind == tIdent && (t.text == "true" || t.text == "false"):
		return Arg{Kind: ArgBool, Bool: t.text == "true"}, nil
	case t.kind == tNumber:
		f, err := strconv.ParseFloat(t.text, 64)
		if err != nil {
			return Arg{}, errAt(CodeSyntax, t.pos, "number out of range")
		}
		a := Arg{Kind: ArgNumber, Num: f}
		if n, err := strconv.ParseInt(t.text, 10, 64); err == nil {
			a.Int, a.IsInt = n, true
		}
		return a, nil
	}
	return Arg{}, errAt(CodeSyntax, t.pos, "expected a string, number, true or false")
}
