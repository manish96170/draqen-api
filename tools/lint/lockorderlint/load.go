package main

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/typedkit"
)

var modRE = regexp.MustCompile(`(?m)^module\s+(\S+)`)

// loader type-checks the in-scope packages from source and resolves every other import from the compiler's export data, obtained with
// one `go list -deps -export` call: one package load per run, no source importer.
type loader struct {
	root, mod string
	hasMod    bool
	fset      *token.FileSet
	byPath    map[string]*typedkit.Pkg
	busy      map[string]bool
	export    map[string]string
	gc        types.ImporterFrom
}

func load(root string) (*typedkit.World, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	l := &loader{root: abs, mod: typedkit.DefaultModule, fset: token.NewFileSet(), byPath: map[string]*typedkit.Pkg{}, busy: map[string]bool{}, export: map[string]string{}}
	if b, err := os.ReadFile(filepath.Join(abs, "go.mod")); err == nil {
		l.hasMod = true
		if m := modRE.FindSubmatch(b); m != nil {
			l.mod = string(m[1])
		}
	}
	w := &typedkit.World{Fset: l.fset, Mod: l.mod}
	if err := l.parse(w); err != nil {
		return nil, err
	}
	if err := l.listExports(); err != nil && l.hasMod {
		return nil, err
	}
	l.gc = importer.ForCompiler(l.fset, "gc", l.lookup).(types.ImporterFrom)
	for _, pk := range l.byPath {
		l.check(pk)
		w.Pkgs = append(w.Pkgs, pk)
	}
	sort.Slice(w.Pkgs, func(i, j int) bool { return w.Pkgs[i].Rels[0] < w.Pkgs[j].Rels[0] })
	return w, nil
}

func (l *loader) parse(w *typedkit.World) error {
	return filepath.WalkDir(l.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(l.root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() || !inScope(rel) {
			return nil
		}
		f, perr := parser.ParseFile(l.fset, p, nil, parser.SkipObjectResolution|parser.ParseComments)
		if perr != nil || f == nil {
			return fmt.Errorf("%s: unparseable, refusing to pass it: %v", rel, perr)
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		ip := l.mod + "/" + dir + "#" + f.Name.Name
		pk := l.byPath[ip]
		if pk == nil {
			pk = &typedkit.Pkg{Dir: dir, Path: l.mod + "/" + dir}
			l.byPath[ip] = pk
		}
		pk.Rels, pk.Files = append(pk.Rels, rel), append(pk.Files, f)
		return nil
	})
}

func (l *loader) check(pk *typedkit.Pkg) {
	if pk.Types != nil || l.busy[pk.Path] {
		return
	}
	l.busy[pk.Path] = true
	pk.Info = &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{}, Implicits: map[ast.Node]types.Object{}}
	cfg := types.Config{Importer: l, Error: func(error) {}, FakeImportC: true}
	pk.Types, _ = cfg.Check(pk.Path, l.fset, pk.Files, pk.Info)
	delete(l.busy, pk.Path)
}

func (l *loader) Import(path string) (*types.Package, error) { return l.ImportFrom(path, l.root, 0) }

func (l *loader) ImportFrom(path, dir string, mode types.ImportMode) (*types.Package, error) {
	if strings.HasPrefix(path, l.mod+"/") {
		for _, pk := range l.byPath {
			if pk.Path == path {
				l.check(pk)
				if pk.Types != nil {
					return pk.Types, nil
				}
			}
		}
	}
	return l.gc.ImportFrom(path, dir, mode)
}
