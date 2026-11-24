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
			for _, f := range k.rec {
				f.out = append(f.out, r)
			}
			saved := s.defers
			*s = *r
			s.defers = saved
			return
		}
	}
	nf, body := k.enter(fr, s, t, bs)
	if nf == nil {
		return
	}
	if t.lit != nil {
		defer delete(k.stack, t.lit)
	} else {
		defer delete(k.stack, t.fn)
	}
	if k.depth >= maxDepth {
		k.cut(fr, t, "the call chain is deeper than the tool follows")
		return
	}
	var id any = t.fn
	if t.lit != nil {
		id = t.lit
	}
	nrec, logAt := len(k.rec), len(k.hitLog)
	defer func() { k.rec = k.rec[:nrec]; delete(k.sum, id) }()
	entry := s.clone()
	saved := s.defers
	res := k.passes(fr, s, entry, nf, body, id, t, nrec)
	*s = *res
	s.defers, s.dead = saved, false
	if memo && !k.incomplete(id, logAt) {
		r := s.clone()
		r.defers = nil
		k.memo[key] = r
	}
}

// passes walks the body from the entry state; a function that meets its own recursion is walked again with the summary of the previous
// pass until the summary stops growing.
func (k *walker) passes(fr *frame, s, entry *st, nf *frame, body *ast.BlockStmt, id any, t target, nrec int) *st {
	var res *st
	for pass := 0; ; pass++ {
		hitAt := len(k.hitLog)
		nf.out, nf.pan, nf.recovers = nil, nil, false
		k.rec = k.rec[:nrec]
		*s = *entry
		s.defers, s.dead = nil, false
		k.depth++
		k.block(nf, s, body.List)
		if !s.dead {
			k.exit(nf, s, true)
		}
		k.depth--
		if res = joinExits(nf); res == nil {
			res = entry.clone()
		}
		prev := k.sum[id]
		if !k.hitSelf(id, hitAt) || prev != nil && prev.seen == res.seen && prev.syncs == res.syncs {
			return res
		}
		if pass >= 4 {
			k.cut(fr, t, "a recursive call did not reach a fixed point")
			return res
		}
		k.sum[id] = res
	}
}

type memoKey struct {
	fn    *types.Func
	seen  uint16
	syncs uint8
}

// enter builds the frame of a call: the literal's captured bindings or the declared function's own, plus the function-value arguments
// bound to the parameters. It returns nil for a call it must not follow (a recursion, a function without a body).
func (k *walker) enter(fr *frame, s *st, t target, bs []bind) (*frame, *ast.BlockStmt) {
	nf := &frame{env: map[types.Object][]target{}}
	var body *ast.BlockStmt
	var sig *types.Signature
	if t.lit != nil {
		if k.stack[t.lit] {
			k.recursed(s, t.lit, true)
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
		if d.fd == nil {
			return nil, nil
		}
		if k.stack[t.fn] {
			k.recursed(s, t.fn, k.w.strict[t.fn])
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
