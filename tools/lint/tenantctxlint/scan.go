package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

type unit struct {
	rel  string
	fset *token.FileSet
	file *ast.File
	im   lintkit.Imports
}

// pvar is one package-level variable.
type pvar struct {
	name     string
	u        *unit
	spec     *ast.ValueSpec
	idx      int
	line     int
	sentinel bool
	static   bool
	written  bool
}

type pkgInfo struct {
	dir   string
	files []*unit
	vars  map[string]*pvar
	specs map[*ast.ValueSpec]bool
	acc   map[string]*pvar
}

func inScope(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "testdata/") {
		return false
	}
	return (strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/")) && !strings.HasPrefix(rel, "internal/gen/")
}

var modRE = regexp.MustCompile(`(?m)^module\s+(\S+)`)

func modulePath(root string) string {
	if b, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
		if m := modRE.FindSubmatch(b); m != nil {
			return string(m[1])
		}
	}
	return "example.test/m"
}

// load parses every in-scope file; the result is keyed by import path. A file that does not parse is an error.
func load(root string) (map[string]*pkgInfo, error) {
	mod, pkgs := modulePath(root), map[string]*pkgInfo{}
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
		dir := filepath.ToSlash(filepath.Dir(rel))
		ip := mod + "/" + dir
		if pkgs[ip] == nil {
			pkgs[ip] = &pkgInfo{dir: dir, vars: map[string]*pvar{}, specs: map[*ast.ValueSpec]bool{}, acc: map[string]*pvar{}}
		}
		pkgs[ip].files = append(pkgs[ip].files, &unit{rel, fset, file, lintkit.ImportsOf(file)})
		return nil
	})
	for _, p := range pkgs {
		p.collectVars()
	}
	for _, p := range pkgs {
		p.collectAccessors()
	}
	return pkgs, err
}

func (p *pkgInfo) collectVars() {
	for _, u := range p.files {
		for _, d := range u.file.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, s := range gd.Specs {
				vs := s.(*ast.ValueSpec)
				p.specs[vs] = true
				for i, id := range vs.Names {
					if id.Name == "_" {
						continue
					}
					v := &pvar{name: id.Name, u: u, spec: vs, idx: i, line: u.fset.Position(id.Pos()).Line}
					v.sentinel, v.static = classify(v, u.im)
					p.vars[id.Name] = v
				}
			}
		}
	}
}

// collectAccessors records the functions whose only statement returns a package-level variable.
func (p *pkgInfo) collectAccessors() {
	for _, u := range p.files {
		for _, d := range u.file.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil || len(fd.Body.List) != 1 {
				continue
			}
			if r, ok := fd.Body.List[0].(*ast.ReturnStmt); ok && len(r.Results) == 1 {
				w := &writer{p: p, u: u, alias: map[*ast.Object]*pvar{}}
				if v := w.root(r.Results[0]); v != nil {
					p.acc[fd.Name.Name] = v
				}
			}
		}
	}
}
