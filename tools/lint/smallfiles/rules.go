package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

const (
	handlerLimit = 80
	fileLimit    = 150
	funcWarn     = 60
	funcFail     = 100
	dumpingFuncs = 3
)

// Violation is one finding in `file:line: rule: message` form.
type Violation struct {
	File, Rule, Msg string
	Line            int
	Warn            bool
}

func (v Violation) String() string {
	return fmt.Sprintf("%s:%d: %s: %s", v.File, v.Line, v.Rule, v.Msg)
}

var moduleName = regexp.MustCompile(`^((handler|service|repo)_[a-z0-9_]+|(module|ports|types|errors|doc)(_[a-z0-9_]+)?|[a-z0-9_]+_test)\.go$`)

func isHandlerFile(base string) bool {
	return strings.HasPrefix(base, "handler_") && !strings.HasSuffix(base, "_test.go")
}

// moduleFile reports whether rel is inside internal/<module> (platform and gen are exempt from the name rule).
func moduleFile(rel string) bool {
	return strings.HasPrefix(rel, "internal/") && !strings.HasPrefix(rel, "internal/platform/") && !strings.HasPrefix(rel, "internal/gen/") && strings.Count(rel, "/") >= 2
}

// isHandler matches func(ctx context.Context, r *router.Request).
func isHandler(fn *ast.FuncDecl, im lintkit.Imports) bool {
	ps := fn.Type.Params.List
	if !fn.Name.IsExported() || len(ps) != 2 || len(ps[0].Names) > 1 || len(ps[1].Names) > 1 {
		return false
	}
	return selector(ps[0].Type, im, "context", "Context") && selector(unstar(ps[1].Type), im, "router", "Request") && isStar(ps[1].Type)
}

func isStar(e ast.Expr) bool { _, ok := e.(*ast.StarExpr); return ok }

func unstar(e ast.Expr) ast.Expr {
	if s, ok := e.(*ast.StarExpr); ok {
		return s.X
	}
	return e
}

// selector matches pkg.name where pkg is whatever local name the file gives the import whose last path element is pkg; a file without that import falls back to the plain package name.
func selector(e ast.Expr, im lintkit.Imports, pkg, name string) bool {
	s, ok := e.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != name {
		return false
	}
	id, ok := s.X.(*ast.Ident)
	if !ok {
		return false
	}
	if p, imported := im.Names[id.Name]; imported {
		return path.Base(p) == pkg
	}
	return id.Name == pkg
}

func checkFile(root, rel string, allow lintkit.Allow) []Violation {
	out := checkAll(root, rel)
	if allow.Covers(rel, len(out)) {
		return nil
	}
	return out
}

func checkAll(root, rel string) []Violation {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(root, rel)))
	if err != nil {
		return []Violation{{File: rel, Line: 1, Rule: "read", Msg: err.Error()}}
	}
	base := filepath.Base(rel)
	var out []Violation
	limit, kind := fileLimit, "file"
	if isHandlerFile(base) {
		limit, kind = handlerLimit, "handler file"
	} else if strings.HasSuffix(base, "_test.go") {
		kind = "test file"
	}
	if n := countCode(string(data)); n > limit {
		out = append(out, Violation{File: rel, Line: 1, Rule: "file-length", Msg: fmt.Sprintf("%s has %d code lines, limit %d", kind, n, limit)})
	}
	if moduleFile(rel) && !moduleName.MatchString(base) {
		out = append(out, Violation{File: rel, Line: 1, Rule: "file-name", Msg: "module files are handler_*, service_*, repo_*, module, ports, types, errors, doc or *_test"})
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, data, 0)
	if err != nil {
		return append(out, Violation{File: rel, Line: 1, Rule: "parse", Msg: err.Error()})
	}
	return append(out, checkFuncs(rel, base, fset, file, lintkit.ImportsOf(file))...)
}

func checkFuncs(rel, base string, fset *token.FileSet, file *ast.File, im lintkit.Imports) []Violation {
	var out []Violation
	funcs, handlers := 0, 0
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		funcs++
		start := fset.Position(fn.Pos()).Line
		size := fset.Position(fn.End()).Line - start + 1
		if isHandlerFile(base) && isHandler(fn, im) {
			if handlers++; handlers > 1 {
				out = append(out, Violation{File: rel, Line: start, Rule: "one-handler", Msg: fn.Name.Name + " is a second exported handler in this file"})
			}
		}
		switch {
		case size > funcFail:
			out = append(out, Violation{File: rel, Line: start, Rule: "func-length", Msg: fmt.Sprintf("%s has %d lines, limit %d", fn.Name.Name, size, funcFail)})
		case size > funcWarn:
			out = append(out, Violation{File: rel, Line: start, Rule: "func-length", Warn: true, Msg: fmt.Sprintf("%s has %d lines, warn above %d", fn.Name.Name, size, funcWarn)})
		}
	}
	if (strings.HasPrefix(base, "util") || strings.HasPrefix(base, "helpers")) && funcs > dumpingFuncs {
		out = append(out, Violation{File: rel, Line: 1, Rule: "dumping-ground", Msg: fmt.Sprintf("util/helpers files hold at most %d funcs", dumpingFuncs)})
	}
	return out
}
