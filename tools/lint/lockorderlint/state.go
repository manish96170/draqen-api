package main

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"

	"github.com/manish96170/draqen-api/internal/platform/syncid"
	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

// st is the lock-order state of the one transaction on one path: the classes reached, the allocations made, and the deferred calls
// registered so far in the current function (they run last-in, first-out when a path leaves it).
type st struct {
	seen   uint16
	syncs  uint8
	dead   bool
	defers []dfr
}

type dfr struct {
	call *ast.CallExpr
	fr   *frame
}

func (s *st) clone() *st { c := *s; return &c }

// join folds the state of another live path into s (union of what any path reached; the longer deferred list wins).
func (s *st) join(o *st) {
	if o.dead {
		return
	}
	if s.dead {
		*s = *o
		return
	}
	s.seen |= o.seen
	s.syncs = max(s.syncs, o.syncs)
	if len(o.defers) > len(s.defers) {
		s.defers = o.defers
	}
}

func (k *walker) flag(fr *frame, pos token.Pos, rule, msg string) {
	if !k.report {
		return
	}
	ps := k.w.tw.Fset.Position(pos)
	rel, err := filepath.Rel(k.w.root, ps.Filename)
	if err != nil {
		rel = ps.Filename
	}
	k.w.out = append(k.w.out, finding{filepath.ToSlash(rel), ps.Line, rule, msg})
}

// apply runs one class of a statement or allocation against the state of the path: against every class already reached (the table of
// syncid.Violates), and against a second allocation.
func (k *walker) apply(fr *frame, s *st, pos token.Pos, c syncid.Class, what string) {
	k.touched++
	for p := syncid.ClassNone; p <= syncid.ClassPrivate; p++ {
		if s.seen&(1<<p) == 0 || !syncid.Violates(p, c) {
			continue
		}
		switch {
		case p == syncid.ClassSync && c == syncid.ClassSync:
			k.flag(fr, pos, "second-allocation", what+" allocates a second sync id in the same transaction (one id per chunk, never per row)")
		case p == syncid.ClassSync:
			k.flag(fr, pos, "after-sync", what+" reaches "+c.String()+" after the sync id allocation (lock order step 8 is last)")
		default:
			k.flag(fr, pos, "lock-order", what+" reaches "+c.String()+" after "+p.String()+" (data-model/02 3.1)")
		}
	}
	s.seen |= 1 << c
	if c == syncid.ClassSync {
		s.syncs++
	}
}

func (k *walker) opaqueSQL(fr *frame, s *st, pos token.Pos, what, why string) {
	k.touched++
	if s.syncs > 0 {
		k.flag(fr, pos, "sql-unprovable", what+" runs SQL that "+why+" after the sync id allocation")
	}
}

type frame struct {
	p   *typedkit.Pkg
	f   *ast.File
	fn  *types.Func
	env map[types.Object][]target
	out []*st
}
