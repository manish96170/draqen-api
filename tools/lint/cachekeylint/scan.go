package main

import (
	"fmt"
	"go/ast"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

func inScope(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "testdata/") {
		return false
	}
	if strings.HasPrefix(rel, "internal/platform/tenantcache/") || strings.HasPrefix(rel, "internal/gen/") {
		return false
	}
	return strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/")
}

func load(root string) (map[string]*pkgInfo, error) {
	pkgs := map[string]*pkgInfo{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() || !inScope(rel) {
			return nil
		}
		fset, file, perr := lintkit.Parse(root, rel)
		if perr != nil || file == nil {
			return fmt.Errorf("%s: unparseable, refusing to pass it: %v", rel, perr)
		}
		dir := filepath.Dir(rel)
		if pkgs[dir] == nil {
			pkgs[dir] = &pkgInfo{good: map[string]bool{}, sites: map[string][]site{}, busy: map[string]bool{}}
		}
		pkgs[dir].files = append(pkgs[dir].files, &unit{rel, fset, file, lintkit.ImportsOf(file)})
		return nil
	})
	return pkgs, err
}

// summarize marks the functions and methods whose every return is a tenantcache key (a name shared by several methods needs all of them).
func (p *pkgInfo) summarize() {
	for round := 0; round < 4; round++ {
		next := map[string]bool{}
		for _, u := range p.files {
			for _, d := range u.file.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil || fd.Type.Results == nil || len(fd.Type.Results.List) != 1 || typeName(fd.Type.Results.List[0].Type) != "string" {
					continue
				}
				ok = true
				c := newCtx(u, p, fd, fd)
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					if _, lit := n.(*ast.FuncLit); lit {
						return false
					}
					if r, isRet := n.(*ast.ReturnStmt); isRet && (len(r.Results) != 1 || c.why(r.Results[0], r.Pos(), map[*ast.Object]bool{}) != "") {
						ok = false
					}
					return true
				})
				if prev, seen := next[fd.Name.Name]; !seen || prev {
					next[fd.Name.Name] = ok
				}
			}
		}
		p.good = next
	}
}

func run(root string) (out []finding, err error) {
	pkgs, err := load(root)
	if err != nil {
		return nil, err
	}
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("internal error, refusing to pass: %v", r)
		}
	}()
	for _, p := range pkgs {
		p.summarize()
		ctxs := p.collectSites()
		for d, c := range ctxs {
			out = append(out, c.check(d)...)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, nil
}

// collectSites builds the context of every declaration and indexes the calls of package functions by name.
func (p *pkgInfo) collectSites() map[ast.Decl]*ctx {
	ctxs := map[ast.Decl]*ctx{}
	for _, u := range p.files {
		for _, d := range u.file.Decls {
			fd, _ := d.(*ast.FuncDecl)
			if fd != nil && fd.Body == nil {
				continue
			}
			c := newCtx(u, p, fd, d)
			ctxs[d] = c
			ast.Inspect(d, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch f := ast.Unparen(call.Fun).(type) {
				case *ast.Ident:
					p.sites[f.Name] = append(p.sites[f.Name], site{c, call})
				case *ast.SelectorExpr:
					if id, ok := f.X.(*ast.Ident); !ok || u.im.Pkg(id) == "" {
						p.sites[f.Sel.Name] = append(p.sites[f.Sel.Name], site{c, call})
					}
				}
				return true
			})
		}
	}
	return ctxs
}

func (c *ctx) check(root ast.Node) []finding {
	u := c.u
	calls, keys := c.sinks(root)
	errs := c.errBranches(root)
	var out []finding
	for i, call := range calls {
		line := u.fset.Position(call.Pos()).Line
		for _, r := range errs {
			if call.Pos() >= r[0] && call.Pos() < r[1] {
				out = append(out, finding{u.rel, line, "error-key", "cache access in the branch where the key is an error key"})
			}
		}
		if c.nonString(keys[i]) {
			continue
		}
		if why := c.why(keys[i], call.Pos(), map[*ast.Object]bool{}); why != "" {
			rule := "key-not-tenantcache"
			if strings.HasPrefix(why, "error key") {
				rule = "error-key"
			}
			out = append(out, finding{u.rel, line, rule, why})
		}
	}
	return out
}
