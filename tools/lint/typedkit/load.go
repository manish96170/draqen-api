// Package typedkit loads the in-scope Go files of a repository with full type information for the tenancy lints. It fails closed:
// an unparseable file, a failed go list, an unresolved import or any type error is an error, never a partial result.
package typedkit

import (
	"errors"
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

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

// DefaultModule is the module path used when the root has no go.mod.
const DefaultModule = "github.com/manish96170/draqen-api"

// CachePath is the only import path accepted as the tenantcache package.
const CachePath = DefaultModule + "/internal/platform/tenantcache"

// Pkg is one directory of in-scope files, type-checked.
type Pkg struct {
	Dir   string
	Path  string
	Rels  []string
	Files []*ast.File
	Types *types.Package
	Info  *types.Info
}

// World is every loaded package of one run.
type World struct {
	Fset *token.FileSet
	Mod  string
	Pkgs []*Pkg
}

var modRE = regexp.MustCompile(`(?m)^module\s+(\S+)`)

func modulePath(root string) string {
	if b, err := os.ReadFile(filepath.Clean(filepath.Join(root, "go.mod"))); err == nil {
		if m := modRE.FindSubmatch(b); m != nil {
			return string(m[1])
		}
	}
	return DefaultModule
}

type loader struct {
	root, mod string
	byPath    map[string]*Pkg
	byImport  map[string]*Pkg
	busy      map[string]bool
	fset      *token.FileSet
	exp       map[string]string // import path -> export data file, from go list -export (this load only)
	gc        types.Importer
	src       types.ImporterFrom
	errs      []string
	pending   map[string]bool // not-yet-generated packages (see pending.go)
	tolerated map[string]bool // files whose type errors are ignored for that reason
}

// Load parses and type-checks every file for which inScope(rel) holds. All state (file set, export map, importers) belongs to this
// one call, so nothing leaks between module roots, build flags or environments in the same process.
func Load(root string, inScope func(rel string) bool) (*World, error) {
	return lintkit.Stable("typedkit", lintkit.IgnoreGenerated, func(seen lintkit.Seen) (*World, error) { return load(root, inScope, seen) })
}

func load(root string, inScope func(rel string) bool, seen lintkit.Seen) (*World, error) {
	fset := token.NewFileSet()
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	l := &loader{root: abs, mod: modulePath(root), byPath: map[string]*Pkg{}, byImport: map[string]*Pkg{}, busy: map[string]bool{}, fset: fset, exp: map[string]string{}, pending: map[string]bool{}, tolerated: map[string]bool{}}
	w := &World{Fset: fset, Mod: l.mod}
	err = lintkit.Walk(root, seen, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() || !inScope(rel) {
			return nil
		}
		f, perr := parser.ParseFile(w.Fset, p, nil, parser.SkipObjectResolution|parser.ParseComments)
		if perr != nil || f == nil {
			return fmt.Errorf("%s: unparseable, refusing to pass it: %w", rel, perr)
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		ip := l.mod + "/" + dir + "#" + f.Name.Name
		pk := l.byPath[ip]
		if pk == nil {
			pk = &Pkg{Dir: dir, Path: l.mod + "/" + dir}
			l.byPath[ip] = pk
		}
		pk.Rels, pk.Files = append(pk.Rels, rel), append(pk.Files, f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, pk := range l.byPath {
		l.byImport[pk.Path] = pk
	}
	l.markPending(fset)
	if err := l.resolveExports(); err != nil {
		if len(l.errs) > 0 {
			err = fmt.Errorf("%w\n%s", err, l.report(len(l.byPath)))
		}
		return nil, err
	}
	for _, pk := range l.byPath {
		l.check(pk, w.Fset)
		w.Pkgs = append(w.Pkgs, pk)
	}
	if len(l.errs) > 0 {
		return nil, errors.New(l.report(len(w.Pkgs)))
	}
	sort.Slice(w.Pkgs, func(i, j int) bool { return w.Pkgs[i].Rels[0] < w.Pkgs[j].Rels[0] })
	return w, nil
}

func (l *loader) check(pk *Pkg, fset *token.FileSet) {
	if pk.Types != nil || l.busy[pk.Path] {
		return
	}
	l.busy[pk.Path] = true
	pk.Info = &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{}, Implicits: map[ast.Node]types.Object{}}
	cfg := types.Config{Importer: l, Error: l.record, FakeImportC: true}
	pk.Types, _ = cfg.Check(pk.Path, fset, pk.Files, pk.Info)
	delete(l.busy, pk.Path)
}

// Import resolves a loaded package from its files and everything else from compiler export data. A failure is returned, which
// the type-check turns into a load error. Only the LINT_SOURCE_IMPORTER reference mode uses the source importer.
func (l *loader) Import(path string) (*types.Package, error) {
	if pk := l.byImport[path]; pk != nil {
		l.check(pk, l.fset)
		if pk.Types != nil {
			return pk.Types, nil
		}
		return nil, fmt.Errorf("package %s did not type-check", path)
	}
	if l.pending[path] {
		return types.NewPackage(path, filepath.Base(path)), nil
	}
	if l.gc != nil {
		if _, ok := l.exp[path]; !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return l.gc.Import(path)
	}
	if l.src == nil {
		l.src = importer.ForCompiler(l.fset, "source", nil).(types.ImporterFrom)
	}
	return l.src.ImportFrom(path, l.root, 0)
}

// report lists every error kept, sorted and never truncated, with the accounting of the run.
func (l *loader) report(pkgs int) string {
	sort.Strings(l.errs)
	return fmt.Sprintf("type-check failed, refusing to pass an unanalysed tree: %d errors kept, %d packages loaded:\n\t%s", len(l.errs), pkgs, strings.Join(l.errs, "\n\t"))
}
