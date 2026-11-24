package main

import (
	"go/ast"
	"go/constant"
	"go/types"

	"github.com/manish96170/draqen-api/internal/platform/syncid"
	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

const modEvents = "/internal/platform/events"

var stmtNames = map[string]bool{"Exec": true, "Query": true, "QueryRow": true, "Queue": true, "CopyFrom": true}

// stmtTypes lists, per package, the receiver types whose statement methods run SQL; every type of the module's db package counts.
var stmtTypes = map[string]map[string]bool{pgxPath: {"Tx": true, "Conn": true, "Batch": true}, poolPath: {"Pool": true, "Conn": true, "Tx": true}}

func (w *world) isSync(fn *types.Func) bool {
	sig, _ := fn.Type().(*types.Signature)
	return fn.Pkg() != nil && fn.Pkg().Path() == w.tw.Mod+modSync && fn.Name() == "NextSyncID" && sig != nil && sig.Recv() == nil
}

// syncRef recognises the import path and member name when the package did not load, so the object is missing.
func (w *world) syncRef(p *typedkit.Pkg, f *ast.File, e ast.Expr) bool {
	path := w.tw.Mod + modSync
	switch x := ast.Unparen(e).(type) {
	case *ast.SelectorExpr:
		id, ok := x.X.(*ast.Ident)
		return ok && x.Sel.Name == "NextSyncID" && p.PkgOf(id) == path
	case *ast.Ident:
		return x.Name == "NextSyncID" && p.Info.Uses[x] == nil && p.Info.Defs[x] == nil && typedkit.DotImports(f)[path]
	}
	return false
}

func (w *world) stmtRecv(fn *types.Func) bool {
	path, name := recvOf(fn)
	return path == w.tw.Mod+modDB || stmtTypes[path][name]
}

func (w *world) stmtMethod(fn *types.Func) bool { return stmtNames[fn.Name()] && w.stmtRecv(fn) }

var benignRecv = map[string]bool{"Commit": true, "Rollback": true, "Close": true, "Begin": true, "Release": true, "Ping": true, "Conn": true,
	"Config": true, "Next": true, "Scan": true, "Err": true, "Stat": true}

// canRunSQL: the type has a statement method, so a value of it can run SQL in the transaction.
func canRunSQL(t types.Type) bool {
	if t == nil {
		return false
	}
	if _, isPtr := t.(*types.Pointer); !isPtr && !types.IsInterface(t) {
		t = types.NewPointer(t)
	}
	ms := types.NewMethodSet(t)
	for i := 0; i < ms.Len(); i++ {
		if fn, ok := ms.At(i).Obj().(*types.Func); ok && stmtNames[fn.Name()] && fn.Name() != "Queue" && takesContext(fn) {
			return true
		}
	}
	return false
}

// touchesTx: the call receives (or is a method of) a value that can run SQL. A receiver counts for every method but the
// transaction-control ones.
func (w *world) touchesTx(p *typedkit.Pkg, x *ast.CallExpr) bool {
	es := append([]ast.Expr{}, x.Args...)
	if s, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok && !benignRecv[s.Sel.Name] {
		es = append(es, s.X)
	}
	for _, e := range es {
		if canRunSQL(p.Info.TypeOf(e)) {
			return true
		}
	}
	return false
}

// allocation applies the sync id allocation; only events.Unit.Seal may make it.
func (k *walker) allocation(fr *frame, s *st, x *ast.CallExpr) {
	path, name := "", ""
	if fr.fn != nil {
		path, name = recvOf(fr.fn)
	}
	inSeal := fr.fn != nil && fr.fn.Name() == "Seal" && path == k.w.tw.Mod+modEvents && name == "Unit"
	if !inSeal && fr.p.Path != k.w.tw.Mod+modSync {
		k.flag(fr, x.Pos(), "sync-caller", "only events.Unit.Seal may allocate a sync id")
	}
	k.apply(fr, s, x.Pos(), syncid.ClassSync, "NextSyncID")
}

// statement classifies the constant SQL of a statement call; a SQL argument that is not a constant is unreadable.
func (k *walker) statement(fr *frame, s *st, x *ast.CallExpr, fn *types.Func) {
	if fn.Name() == "CopyFrom" {
		k.apply(fr, s, x.Pos(), syncid.ClassDomain, "a statement")
		return
	}
	for _, a := range x.Args {
		tv := fr.p.Info.Types[a]
		if tv.Type == nil {
			k.opaqueSQL(fr, s, x.Pos(), "a statement", "cannot be read")
			return
		}
		if b, ok := tv.Type.Underlying().(*types.Basic); !ok || b.Kind() != types.String && b.Kind() != types.UntypedString {
			continue
		}
		if tv.Value == nil || tv.Value.Kind() != constant.String {
			k.opaqueSQL(fr, s, x.Pos(), "a statement", "is not a constant")
			return
		}
		info := classify(constant.StringVal(tv.Value))
		if info.unknown {
			k.flag(fr, x.Pos(), "sql-unprovable", "a statement of a kind the tool cannot classify (LOCK, CALL, DO, EXECUTE and the like can take any lock)")
		}
		for _, c := range info.classes {
			if c == syncid.ClassSync {
				k.allocation(fr, s, x)
			} else {
				k.apply(fr, s, x.Pos(), c, "a statement")
			}
		}
		return
	}
}
