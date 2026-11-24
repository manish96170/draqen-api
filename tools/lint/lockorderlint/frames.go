package main

import (
	"go/ast"
	"go/types"
)

func joinExits(nf *frame) *st {
	var res *st
	for _, o := range nf.out {
		if res == nil {
			res = o
		} else {
			res.join(o)
		}
	}
	if len(nf.out) == 0 {
		for _, o := range nf.pan {
			if res == nil {
				res = o
			} else {
				res.join(o)
			}
		}
	}
	return res
}

// recursed is a call of a function that is being walked: its effect is what the previous pass found (none in the first), and the walk
// of the function repeats until that summary stops growing.
func (k *walker) recursed(s *st, id any, strict bool) {
	if !strict {
		return
	}
	k.hitLog = append(k.hitLog, id)
	if sm := k.sum[id]; sm != nil {
		s.seen |= sm.seen
		s.syncs = max(s.syncs, sm.syncs)
	}
}

func (k *walker) hitSelf(id any, from int) bool {
	for _, h := range k.hitLog[from:] {
		if h == id {
			return true
		}
	}
	return false
}

// incomplete: the walk of id met a recursion of a function that is still being walked above it, so its result rests on a summary that is
// not final and must not be remembered.
func (k *walker) incomplete(id any, from int) bool {
	for _, h := range k.hitLog[from:] {
		if h != id && k.stack[h] {
			return true
		}
	}
	return false
}

// exit leaves the function on this path: its deferred calls run last-in, first-out on the state of the path. A normal exit records the
// state for the caller; a panic only checks the deferred calls.
func (k *walker) exit(fr *frame, s *st, normal bool) {
	stacks := s.defers
	if len(stacks) == 0 {
		stacks = [][]dfr{nil}
	}
	for _, stack := range stacks {
		c := s.clone()
		c.defers = nil
		for i := len(stack) - 1; i >= 0; i-- {
			k.call(stack[i].fr, c, stack[i].call, false)
		}
		if normal || fr.recovers {
			fr.out = append(fr.out, c)
		} else {
			fr.pan = append(fr.pan, c)
		}
	}
	s.dead = true
}

// deferRecovers: the deferred call is a literal or declared function whose body calls the builtin recover, so a panic below it can end in a
// normal return of the function that registered it.
func (k *walker) deferRecovers(fr *frame, x *ast.CallExpr) bool {
	var body *ast.BlockStmt
	info := fr.p.Info
	switch f := ast.Unparen(x.Fun).(type) {
	case *ast.FuncLit:
		body = f.Body
	default:
		if fn := callee(info, f); fn != nil {
			d := k.w.funcs[fn.Origin()]
			body, info = nil, nil
			if d.fd != nil {
				body, info = d.fd.Body, d.p.Info
			}
		}
	}
	found := false
	if body != nil {
		ast.Inspect(body, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "recover" {
					_, bi := info.Uses[id].(*types.Builtin)
					found = found || bi
				}
			}
			return true
		})
	}
	return found
}

// cut records a call the walk did not follow: recursion is walked once, and a chain deeper than maxDepth stops. Both are unanalysed.
func (k *walker) cut(fr *frame, t target, why string) {
	fn := t.fn
	name := ""
	if fn == nil {
		fn = t.in
		name = " closure"
	}
	if fn != nil {
		k.un = append(k.un, unan{"function", fn.FullName() + name, why})
	}
}
