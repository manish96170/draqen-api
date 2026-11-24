package main

import (
	"go/ast"
	"go/types"
)

// invoke walks the body of a function or literal in place, with the state s as its entry state, and leaves in s the join of the states at
// its exits. Function-value arguments are bound to the parameters they are passed for, so a call of the parameter resolves.
func (k *walker) invoke(fr *frame, s *st, t target, bs []bind) {
	k.step()
	var key memoKey
	memo := t.fn != nil && len(bs) == 0 && k.report
	if memo {
		key = memoKey{t.fn, s.seen, s.syncs}
		if r, ok := k.memo[key]; ok {
			saved := s.defers
			*s = *r
			s.defers = saved
			return
		}
	}
	nf, body := k.enter(fr, t, bs)
	if nf == nil {
		return
	}
	if t.lit != nil {
		defer delete(k.stack, t.lit)
	} else {
		defer delete(k.stack, t.fn)
	}
	if k.depth >= maxDepth {
		k.flag(fr, body.Pos(), "unprovable-call", "the call chain is deeper than the tool follows")
		return
	}
	entry := s.clone()
	saved := s.defers
	s.defers, s.dead = nil, false
	k.depth++
	k.block(nf, s, body.List)
	if !s.dead {
		k.exit(nf, s, true)
	}
	k.depth--
	var res *st
	for _, o := range nf.out {
		if res == nil {
			res = o
		} else {
			res.join(o)
		}
	}
	if res == nil {
		res = entry
	}
	*s = *res
	s.defers, s.dead = saved, false
	if memo {
		r := s.clone()
		r.defers = nil
		k.memo[key] = r
	}
}

type memoKey struct {
	fn    *types.Func
	seen  uint16
	syncs uint8
}

// exit leaves the function on this path: its deferred calls run last-in, first-out on the state of the path. A normal exit records the
// state for the caller; a panic only checks the deferred calls.
func (k *walker) exit(fr *frame, s *st, normal bool) {
	c := s.clone()
	for i := len(c.defers) - 1; i >= 0; i-- {
		d := c.defers[i]
		c.defers = c.defers[:i:i]
		k.call(d.fr, c, d.call, false)
	}
	if normal {
		fr.out = append(fr.out, c)
	}
	s.dead = true
}

// enter builds the frame of a call: the literal's captured bindings or the declared function's own, plus the function-value arguments
// bound to the parameters. It returns nil for a call it must not follow (a recursion, a function without a body).
func (k *walker) enter(fr *frame, t target, bs []bind) (*frame, *ast.BlockStmt) {
	nf := &frame{env: map[types.Object][]target{}}
	var body *ast.BlockStmt
	var sig *types.Signature
	if t.lit != nil {
		if k.stack[t.lit] {
			return nil, nil
		}
		k.stack[t.lit] = true
		nf.p, nf.f, nf.fn = t.p, t.f, fr.fn
		body = t.lit.Body
		sig, _ = t.p.Info.TypeOf(t.lit).(*types.Signature)
		for o, v := range fr.env {
			nf.env[o] = v
		}
	} else {
		d := k.w.funcs[t.fn]
		if d.fd == nil || k.stack[t.fn] {
			return nil, nil
		}
		k.stack[t.fn] = true
		nf.p, nf.f, nf.fn, body = d.p, d.f, t.fn, d.fd.Body
		sig, _ = t.fn.Type().(*types.Signature)
	}
	if sig != nil {
		for _, b := range bs {
			if b.i < sig.Params().Len() {
				nf.env[sig.Params().At(b.i)] = b.ts
			}
		}
	}
	return nf, body
}
