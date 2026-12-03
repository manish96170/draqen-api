package typedkit

import (
	"fmt"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// There is no exception for generated code: an import of a package under internal/gen that holds no Go file (generation has not
// run, or failed) is an error naming the fix, whatever build constraint the importing file carries. CI generates before the lints.

func (l *loader) isEmptyGen(path string) bool {
	if !strings.HasPrefix(path, l.mod+"/internal/gen/") {
		return false
	}
	ents, err := os.ReadDir(filepath.Join(l.root, strings.TrimPrefix(path, l.mod+"/")))
	if err != nil {
		return os.IsNotExist(err)
	}
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".go") {
			return false
		}
	}
	return true
}

// markPending marks each such package pending, so go list never sees it and the generated-code error is the one reported, and
// reports every file that imports a generated package which has not been generated.
func (l *loader) markPending(fset *token.FileSet) {
	for _, pk := range l.byPath {
		for _, f := range pk.Files {
			for _, im := range f.Imports {
				if p, err := strconv.Unquote(im.Path.Value); err == nil && l.isEmptyGen(p) {
					l.pending[p] = true
					l.errs = append(l.errs, fmt.Sprintf("%s: imports %s, which is not generated (run make gen-platform)", fset.Position(f.Package).Filename, p))
				}
			}
		}
	}
}

func (l *loader) record(e error) {
	if te, ok := e.(types.Error); ok {
		// Every file is loaded whatever its build constraints, so files for different platforms or tags legitimately declare
		// the same name; the first declaration still resolves, so nothing is left untyped.
		if strings.Contains(te.Msg, "redeclared in this block") || strings.Contains(te.Msg, "other declaration of") {
			return
		}
	}
	l.errs = append(l.errs, e.Error())
}
