package typedkit

import (
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// A file with a //go:build constraint may import a generated package under internal/gen that is not committed and has not been
// generated (an empty directory): the build tag keeps a plain checkout compiling. That one case cannot be resolved and is
// tolerated: the import is empty and type errors inside that file are ignored. Every other unresolved import is an error.

func hasConstraint(f *ast.File) bool {
	for _, g := range f.Comments {
		if g.Pos() >= f.Package {
			break
		}
		for _, c := range g.List {
			if strings.HasPrefix(c.Text, "//go:build ") {
				return true
			}
		}
	}
	return false
}

func (l *loader) isPending(path string) bool {
	if !strings.HasPrefix(path, l.mod+"/internal/gen/") {
		return false
	}
	ents, err := os.ReadDir(filepath.Join(l.root, strings.TrimPrefix(path, l.mod+"/")))
	if err != nil {
		return false
	}
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".go") {
			return false
		}
	}
	return true
}

// markPending records the files that import a not-yet-generated package under a build constraint.
func (l *loader) markPending(fset *token.FileSet) {
	for _, pk := range l.byPath {
		for _, f := range pk.Files {
			if !hasConstraint(f) {
				continue
			}
			for _, im := range f.Imports {
				if p, err := strconv.Unquote(im.Path.Value); err == nil && l.isPending(p) {
					l.pending[p] = true
					l.tolerated[fset.Position(f.Package).Filename] = true
				}
			}
		}
	}
}

func (l *loader) record(e error) {
	if te, ok := e.(types.Error); ok {
		if l.tolerated[te.Fset.Position(te.Pos).Filename] {
			return
		}
		// Every file is loaded whatever its build constraints, so files for different platforms or tags legitimately declare
		// the same name; the first declaration still resolves, so nothing is left untyped.
		if strings.Contains(te.Msg, "redeclared in this block") || strings.Contains(te.Msg, "other declaration of") {
			return
		}
	}
	l.errs = append(l.errs, e.Error())
}
