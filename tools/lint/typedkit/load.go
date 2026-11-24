// Package typedkit loads the in-scope Go files of a repository with full type information for the tenancy lints. Type errors are
// tolerated (an import that cannot be resolved becomes an empty package that still carries its path), unparseable files are an error.
package typedkit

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
	"sync"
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

var shared = struct {
	sync.Mutex
	fset *token.FileSet
	src  types.ImporterFrom
	exp  map[string]string // import path -> export data file, from go list -export
	gc   types.Importer
}{fset: token.NewFileSet(), exp: map[string]string{}}

var modRE = regexp.MustCompile(`(?m)^module\s+(\S+)`)

func modulePath(root string) string {
	if b, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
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
}

// Load parses and type-checks every file for which inScope(rel) holds. The lock is held for the whole run (the importer is shared).
func Load(root string, inScope func(rel string) bool) (*World, error) {
	shared.Lock()
	defer shared.Unlock()
	if shared.src == nil {
		shared.src = importer.ForCompiler(shared.fset, "source", nil).(types.ImporterFrom)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	l := &loader{root: abs, mod: modulePath(root), byPath: map[string]*Pkg{}, byImport: map[string]*Pkg{}, busy: map[string]bool{}}
	w := &World{Fset: shared.fset, Mod: l.mod}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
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
			return fmt.Errorf("%s: unparseable, refusing to pass it: %v", rel, perr)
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
	l.resolveExports()
	for _, pk := range l.byPath {
		l.check(pk, w.Fset)
		w.Pkgs = append(w.Pkgs, pk)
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
	cfg := types.Config{Importer: l, Error: func(error) {}, FakeImportC: true}
	pk.Types, _ = cfg.Check(pk.Path, fset, pk.Files, pk.Info)
	delete(l.busy, pk.Path)
}

// Import resolves a module package from the loaded files and anything else from compiler export data, falling back to the source
// importer for a path that go list cannot export.
func (l *loader) Import(path string) (*types.Package, error) {
	if strings.HasPrefix(path, l.mod+"/") {
		if pk := l.byImport[path]; pk != nil {
			l.check(pk, shared.fset)
			if pk.Types != nil {
				return pk.Types, nil
			}
		}
	}
	if shared.gc != nil && os.Getenv("LINT_SOURCE_IMPORTER") == "" {
		if _, ok := shared.exp[path]; ok {
			if p, err := shared.gc.Import(path); err == nil {
				return p, nil
			}
		}
	}
	return shared.src.ImportFrom(path, l.root, 0)
}
