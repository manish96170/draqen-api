package smart

// evalExpr resolves one expression: lookup, filter chain, then the runtime taint check.
func (s *state) evalExpr(e *Expr) (Value, error) {
	s.cur = e
	if err := s.b.Step(); err != nil {
		return Value{}, err
	}
	if !IsRoot(e.Path[0].Name) {
		return Value{}, &Error{Code: CodeUnknownNS, Pos: e.Pos, Path: PathString(e.Path), Detail: "namespace is not allowed"}
	}
	v, err := s.lookup(e)
	if err != nil {
		return Value{}, err
	}
	for i := range e.Filters {
		if err := s.b.Step(); err != nil {
			return Value{}, err
		}
		if v, err = e.Filters[i].spec.run(s, v, &e.Filters[i]); err != nil {
			return Value{}, err
		}
		if err := s.b.Check(); err != nil {
			return Value{}, err
		}
		if len(v.S) > MaxInputBytes {
			return Value{}, errAt(CodeLimit, e.Pos, "intermediate value larger than %d bytes", MaxInputBytes)
		}
	}
	if e.urlStart && s.sink == SinkHTML && !urlSchemeOK(v.raw()) {
		return Value{}, &Error{Code: CodeURLScheme, Pos: e.Pos, Path: PathString(e.Path), Detail: "URL scheme not allowed"}
	}
	if s.env.External && v.Kind != KMissing && taintOf(v) != CustomerSafe {
		return Value{}, &Error{Code: CodeInternalToExternal, Pos: e.Pos, Path: PathString(e.Path), Detail: "internal value in an external sink"}
	}
	return v, nil
}

// lookup asks the provider for the leading name segments, then walks index and key segments in the result.
func (s *state) lookup(e *Expr) (Value, error) {
	n := 0
	for n < len(e.Path) && !e.Path[n].IsIndex {
		n++
	}
	r := s.callProvider(e.Path[:n])
	if cerr := s.b.Check(); cerr != nil || s.ctx.Err() != nil {
		return Value{}, errAt(CodeBudget, e.Pos, "evaluation budget of %s exceeded during a lookup", TimeBudget)
	}
	if r.ours != nil {
		r.ours.Pos, r.ours.Path = e.Pos, PathString(e.Path)
		return Value{}, r.ours
	}
	if r.err != nil {
		return Value{}, &Error{Code: CodeProvider, Pos: e.Pos, Path: PathString(e.Path), Detail: "provider failed"}
	}
	v, ok := r.v, r.ok
	if !ok || v.Kind == KMissing {
		return Value{}, nil
	}
	if err := validate(v); err != nil {
		return Value{}, err
	}
	for _, seg := range e.Path[n:] {
		if v = step(v, seg); v.Kind == KMissing {
			break
		}
	}
	return v, nil
}

// step applies one [n] or .key segment; a miss is a missing value. The child inherits the parent's own taint.
func step(v Value, seg Seg) Value {
	var child Value
	switch {
	case seg.IsIndex && v.Kind == KList && seg.Index < len(v.L):
		child = v.L[seg.Index]
	case !seg.IsIndex && v.Kind == KObject:
		child = v.O[seg.Name]
	default:
		return Value{}
	}
	child.Taint = max(child.Taint, v.Taint)
	return child
}

// passthrough reports the native value of a single-expression template whose filters keep the type.
func passthrough(e *Expr, v Value) (any, bool) {
	for i := range e.Filters {
		if !e.Filters[i].spec.typed {
			return nil, false
		}
	}
	switch v.Kind {
	case KInt:
		return v.I, true
	case KFloat:
		return v.F, true
	case KBool:
		return v.B, true
	case KUUID:
		return v.S, true
	}
	return nil, false
}
