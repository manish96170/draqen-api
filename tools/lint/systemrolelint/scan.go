package main

import (
	"go/ast"
	"go/token"
	"regexp"
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

var roleSwitch = regexp.MustCompile(`(?i)^\s*(set\s+(local\s+|session\s+)?role\b|reset\s+role\b|set\s+(local\s+|session\s+)?session\s+authorization\b)`)

// fnInfo is one function of a package: its declaration, file and where its system-ness comes from.
type fnInfo struct {
	decl     *ast.FuncDecl
	rel      string
	file     *ast.File
	fset     *token.FileSet
	provider bool // returns a TxOptions built with System: true
}

type pkgScan struct {
	fns    map[string][]*fnInfo // by name (methods and functions together)
	consts map[string]ast.Expr  // package-level string declarations
}

func checkPackage(root string, files []string, tenant map[string]bool) ([]finding, error) {
	ps := &pkgScan{fns: map[string][]*fnInfo{}, consts: map[string]ast.Expr{}}
	var all []*fnInfo
	var out []finding
	for _, rel := range files {
		fset, file, err := lintkit.Parse(root, rel)
		if err != nil {
			return nil, err
		}
		for _, d := range file.Decls {
			switch x := d.(type) {
			case *ast.FuncDecl:
				if x.Body != nil {
					fi := &fnInfo{decl: x, rel: rel, file: file, fset: fset, provider: hasSystemLiteral(x.Body) && returnsTxOptions(x)}
					ps.fns[x.Name.Name] = append(ps.fns[x.Name.Name], fi)
					all = append(all, fi)
				}
			case *ast.GenDecl:
				collect(x, ps.consts)
			}
		}
		if !strings.HasPrefix(rel, "internal/platform/db/") {
			out = append(out, switchFindings(fset, file, rel)...)
		}
	}
	return append(out, ps.systemFindings(all, tenant)...), nil
}

func collect(g *ast.GenDecl, into map[string]ast.Expr) {
	if g.Tok != token.CONST && g.Tok != token.VAR {
		return
	}
	for _, s := range g.Specs {
		if vs, ok := s.(*ast.ValueSpec); ok && len(vs.Names) == len(vs.Values) {
			for i, n := range vs.Names {
				into[n.Name] = vs.Values[i]
			}
		}
	}
}

// hasSystemLiteral reports a composite literal with a field System set to the identifier true (TxOptions{System: true, ...}).
func hasSystemLiteral(body ast.Node) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if kv, ok := n.(*ast.KeyValueExpr); ok {
			k, kID := kv.Key.(*ast.Ident)
			v, vID := kv.Value.(*ast.Ident)
			found = found || (kID && vID && k.Name == "System" && v.Name == "true")
		}
		return !found
	})
	return found
}

// text returns the string a literal or a package-level name stands for (concatenations and Sprintf literal parts included); depth bounds cycles.
func (ps *pkgScan) text(e ast.Expr, depth int) string {
	if depth > 6 {
		return ""
	}
	switch x := e.(type) {
	case *ast.BasicLit:
		if s, err := strconv.Unquote(x.Value); err == nil && x.Kind == token.STRING {
			return s + " "
		}
	case *ast.ParenExpr:
		return ps.text(x.X, depth)
	case *ast.BinaryExpr:
		return ps.text(x.X, depth) + ps.text(x.Y, depth)
	case *ast.Ident:
		if v, ok := ps.consts[x.Name]; ok && ps.isPackageLevel(x, v) {
			return ps.text(v, depth+1)
		}
	}
	return ""
}

// isPackageLevel tells a use of a package-level name from a local of the same name (a local has its own declaration).
func (ps *pkgScan) isPackageLevel(id *ast.Ident, v ast.Expr) bool {
	if id.Obj == nil {
		return true
	}
	vs, ok := id.Obj.Decl.(*ast.ValueSpec)
	if !ok {
		return false
	}
	for _, x := range vs.Values {
		if x == v {
			return true
		}
	}
	return false
}

func returnsTxOptions(fd *ast.FuncDecl) bool {
	if fd.Type.Results == nil {
		return false
	}
	for _, r := range fd.Type.Results.List {
		switch t := r.Type.(type) {
		case *ast.Ident:
			if t.Name == "TxOptions" {
				return true
			}
		case *ast.SelectorExpr:
			if t.Sel.Name == "TxOptions" {
				return true
			}
		}
	}
	return false
}
