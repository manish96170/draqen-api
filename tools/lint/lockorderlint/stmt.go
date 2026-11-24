package main

import (
	"go/ast"
	"go/constant"
	"go/types"

	"github.com/manish96170/draqen-api/internal/platform/syncid"
)

// touchesTx: the call receives (or is a method of) a value that can run SQL: the db package's types, pgx.Tx, pgx.Conn or pgxpool types.
func (k *walker) touchesTx(x *ast.CallExpr, fun ast.Expr) bool {
	es := append([]ast.Expr{}, x.Args...)
	if s, ok := fun.(*ast.SelectorExpr); ok {
		es = append(es, s.X)
	}
	for _, e := range es {
		t := k.p.Info.TypeOf(e)
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		n, ok := t.(*types.Named)
		if !ok || n.Obj().Pkg() == nil {
			continue
		}
		switch path := n.Obj().Pkg().Path(); {
		case path == k.w.tw.Mod+modDB, path == poolPath:
			return true
		case path == pgxPath && (n.Obj().Name() == "Tx" || n.Obj().Name() == "Conn"):
			return true
		}
	}
	return false
}

func (k *walker) allocation(x *ast.CallExpr) fx {
	path, name := "", ""
	if k.fn != nil {
		path, name = recvOf(k.fn)
	}
	inSeal := k.fn != nil && k.fn.Name() == "Seal" && path == k.w.tw.Mod+modEvents && name == "Unit"
	if !inSeal && k.p.Path != k.w.tw.Mod+modSync {
		k.flag(x.Pos(), "sync-caller", "only events.Unit.Seal may allocate a sync id")
	}
	return fx{sync: true}
}

// statement classifies the constant SQL of a statement call; a SQL argument that is not a constant is unreadable.
func (k *walker) statement(x *ast.CallExpr) fx {
	for _, a := range x.Args {
		tv := k.p.Info.Types[a]
		if tv.Type == nil {
			return fx{unk: true}
		}
		if b, ok := tv.Type.Underlying().(*types.Basic); !ok || b.Kind() != types.String && b.Kind() != types.UntypedString {
			continue
		}
		if tv.Value == nil || tv.Value.Kind() != constant.String {
			return fx{unk: true}
		}
		c := syncid.Classify(constant.StringVal(tv.Value))
		if c == syncid.ClassSync {
			return k.allocation(x)
		}
		if c == syncid.ClassNone {
			return fx{}
		}
		return fx{classes: 1 << c}
	}
	return fx{}
}
