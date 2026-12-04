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

// source is every in-scope file of the repository, parsed once; each build configuration selects a subset of it.
type source struct {
	root, mod string
	hasMod    bool
	fset      *token.FileSet
	rels      []string
	files     map[string]*ast.File
	cache     map[string]map[string]string // export data by (GOOS, imports)
}

func readSources(root string) (*source, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	src := &source{root: abs, mod: typedkit.DefaultModule, fset: token.NewFileSet(), files: map[string]*ast.File{}, cache: map[string]map[string]string{}}
	if b, err := os.ReadFile(filepath.Clean(filepath.Join(abs, "go.mod"))); err == nil {
		src.hasMod = true
		if m := modRE.FindSubmatch(b); m != nil {
			src.mod = string(m[1])
		}
	}
	err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(abs, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() || !inScope(rel) {
			return nil
		}
		f, perr := parser.ParseFile(src.fset, p, nil, parser.SkipObjectResolution|parser.ParseComments)
		if perr != nil || f == nil {
			return fmt.Errorf("%s: unparseable, refusing to pass it: %v", rel, perr)
		}
		src.rels, src.files[rel] = append(src.rels, rel), f
		return nil
	})
	sort.Strings(src.rels)
	return src, err
}

// loader type-checks the selected files of one configuration from source and resolves every other import from the compiler's export
// data; every type error is kept, because an incomplete types.Info hides calls.
type loader struct {
	src    *source
	goos   string
	fset   *token.FileSet
	byPath map[string]*typedkit.Pkg
	busy   map[string]bool
	export map[string]string
	gc     types.ImporterFrom
	errs   map[string][]string
}

func (src *source) world(rels []string, goos string) (*typedkit.World, map[string][]string, error) {
	l := &loader{src: src, goos: goos, fset: src.fset, byPath: map[string]*typedkit.Pkg{}, busy: map[string]bool{}, errs: map[string][]string{}}
	for _, rel := range rels {
		f := src.files[rel]
		dir := filepath.ToSlash(filepath.Dir(rel))
		ip := src.mod + "/" + dir + "#" + f.Name.Name
		pk := l.byPath[ip]
		if pk == nil {
			pk = &typedkit.Pkg{Dir: dir, Path: src.mod + "/" + dir}
			l.byPath[ip] = pk
		}
		pk.Rels, pk.Files = append(pk.Rels, rel), append(pk.Files, f)
	}
	exp, err := src.exports(l.byPath, goos)
	if err != nil && src.hasMod {
		return nil, nil, err
	}
	l.export = exp
	l.gc = importer.ForCompiler(l.fset, "gc", l.lookup).(types.ImporterFrom)
	w := &typedkit.World{Fset: l.fset, Mod: src.mod}
	for _, pk := range l.byPath {
		l.check(pk)
		w.Pkgs = append(w.Pkgs, pk)
	}
	sort.Slice(w.Pkgs, func(i, j int) bool { return w.Pkgs[i].Rels[0] < w.Pkgs[j].Rels[0] })
	if len(l.errs) > 0 {
		return nil, nil, l.failure(len(w.Pkgs))
	}
	return w, l.errs, nil
}

func (l *loader) check(pk *typedkit.Pkg) {
	if pk.Types != nil || l.busy[pk.Path] {
		return
	}
	l.busy[pk.Path] = true
	pk.Info = &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{}, Implicits: map[ast.Node]types.Object{}}
	cfg := types.Config{Importer: l, FakeImportC: true, Error: func(err error) { l.errs[pk.Dir] = append(l.errs[pk.Dir], err.Error()) }}
	pk.Types, _ = cfg.Check(pk.Path, l.fset, pk.Files, pk.Info)
	delete(l.busy, pk.Path)
}

func (l *loader) Import(path string) (*types.Package, error) {
	return l.ImportFrom(path, l.src.root, 0)
}

func (l *loader) ImportFrom(path, dir string, mode types.ImportMode) (*types.Package, error) {
	if strings.HasPrefix(path, l.src.mod+"/") {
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

// failure lists every type error kept, sorted and never truncated, with the accounting of the configuration.
func (l *loader) failure(pkgs int) error {
	var all []string
	for _, es := range l.errs {
		all = append(all, es...)
	}
	sort.Strings(all)
	return &typeCheckError{fmt.Sprintf("type-check failed, refusing to pass an unanalysed tree: %d errors kept, %d packages loaded:\n\t%s", len(all), pkgs, strings.Join(all, "\n\t"))}
}

// typeCheckError is the failure of one build configuration; analyse collects it and goes on to the next configuration.
type typeCheckError struct{ msg string }

func (e *typeCheckError) Error() string { return e.msg }
