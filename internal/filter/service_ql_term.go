package filter

import "strings"

var modifiers = map[string]string{"contains": "contains", "rcontains": "contains", "icontains": "containsIgnoreCase", "starts": "startsWith", "ends": "endsWith", "eqi": "eqIgnoreCase"}

// verbatim modifiers write the comparator of the key itself, with no sugar (F07 8.4.5a); with writes several members of one key object.
var verbatim = map[string]bool{"eq": true, "neq": true, "in": true, "nin": true}

const withMod = "with"

// term parses one field term, has/no/is term, mention or free text word.
func (p *parser) term(sc qscope) *qnode {
	t := p.next()
	if p.tooMany(t) {
		return nil
	}
	switch t.kind {
	case tPhrase:
		return p.free(sc, t, quote(t.val), t.start, t.end)
	case tWord:
		if nx := p.peek(); nx.kind == tOp && adj(t, nx) {
			return p.fieldTerm(sc, t)
		}
		return p.free(sc, t, t.s, t.start, t.end)
	case tErr:
		return nil
	}
	p.diags = append(p.diags, qdiag(QLUnexpectedToken, t.start, t.end, "unexpected "+t.s, "token", t.s))
	return nil
}

// tooMany counts one term and reports the 50 term limit.
func (p *parser) tooMany(t token) bool {
	if p.terms++; p.terms > MaxQueryTerms {
		p.stop = true
		p.diags = append(p.diags, qdiag(QLTooComplex, t.start, len(p.src), "more than 50 terms", "max", "50"))
		return true
	}
	return false
}

// free makes a free text node, or a name:v leaf on entities without the `search` key (projects, customers).
func (p *parser) free(sc qscope, t token, text string, start, end int) *qnode {
	if _, ok := find(sc.fields, "search"); ok {
		return &qnode{kind: kFree, text: text, start: start, end: end}
	}
	if nf, ok := find(sc.fields, "name"); ok && nf.Type == TString {
		return &qnode{kind: kLeaf, key: "name", op: "containsIgnoreCase", val: strings.Trim(text, `"`), ops: nf.Ops, start: start, end: end}
	}
	p.diags = append(p.diags, qdiag(QLUnexpectedToken, t.start, t.end, "free text is not available here", "token", t.s).withHint("write field:value"))
	return nil
}

// resolve splits a dotted name into a registry field, an optional nested field of its relation (path) and an optional modifier or
// quantifier: `labels.name.starts`, `state.type`, `title.contains`, `customer.tier`.
func (s qscope) resolve(name string) (fd Field, path, mod string, st int) {
	if f, st := s.lookup(name); st != lkUnknown {
		return f, "", "", st
	}
	base := name
	if i := strings.LastIndex(name, "."); i > 0 {
		last := strings.ToLower(name[i+1:])
		_, isMod := modifiers[last]
		if isMod || quantifiers[last] || verbatim[last] || last == withMod {
			base, mod = name[:i], last
			if f, st := s.lookup(base); st != lkUnknown {
				return f, "", mod, st
			}
		}
	}
	for i := strings.Index(base, "."); i > 0; {
		f, st := s.lookup(base[:i])
		if sub, ok := NestedFields(f.Nested); st != lkUnknown && ok && f.Nested != "" {
			if _, ok := find(sub, strings.ToLower(base[i+1:])); ok {
				return f, strings.ToLower(base[i+1:]), mod, st
			}
		}
		j := strings.Index(base[i+1:], ".")
		if j < 0 {
			break
		}
		i += 1 + j
	}
	return Field{}, "", "", lkUnknown
}

func (p *parser) fieldTerm(sc qscope, t token) *qnode {
	op := p.next()
	name := strings.TrimPrefix(t.s, "@")
	if op.s == ":" && adj(t, op) {
		switch strings.ToLower(name) {
		case "has", "no":
			return p.hasTerm(sc, t, op, strings.ToLower(name) == "no")
		case "is":
			return p.isTerm(sc, t, op)
		}
	}
	fd, path, mod, st := sc.resolve(name)
	if st == lkUnknown {
		p.unknownField(sc, t, name)
		p.skipValues(op)
		return nil
	}
	if st == lkForbidden {
		p.diags = append(p.diags, qdiag(QLFieldForbidden, t.start, t.end, "field "+fd.Key+" is not available", "field", fd.Key))
		p.skipValues(op)
		return nil
	}
	if verbatim[mod] {
		return p.verbatimTerm(t, op, fd, path, mod)
	}
	if nx := p.peek(); op.s == ":" && nx.kind == tLParen && adj(op, nx) {
		if mod == withMod && path == "" {
			return p.withGroup(sc, t, fd)
		}
		if mod != withMod {
			return p.nestedGroup(sc, t, fd, mod)
		}
	}
	if path == "" && (quantifiers[mod] || mod == withMod) {
		p.diags = append(p.diags, qdiag(QLUnexpectedToken, t.start, op.end, "a quantifier needs a ( ... ) group").withHint(t.s+":( ... )"))
		p.skipValues(op)
		return nil
	}
	vals := p.valueList(op)
	if len(vals) == 0 {
		return nil
	}
	return p.fieldLeaf(t, op, fd, path, mod, vals)
}

func (p *parser) unknownField(sc qscope, t token, name string) {
	d := qdiag(QLUnknownField, t.start, t.end, "unknown field "+name, "field", name)
	if near := nearest(name, sc.names(), 5); len(near) > 0 {
		d = d.suggest(t.start, t.end, near...)
	}
	if e := otherEntity(name); e != "" {
		d = d.withHint(name + " is a field of " + e + " queries")
	}
	p.diags = append(p.diags, d)
}
