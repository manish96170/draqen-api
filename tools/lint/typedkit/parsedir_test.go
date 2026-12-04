package typedkit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// parseGoFiles parses the .go files of dir that keep accepts, keyed by path (parser.ParseDir is deprecated).
func parseGoFiles(fset *token.FileSet, dir string, keep func(name string) bool) (map[string]*ast.File, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	files := map[string]*ast.File{}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || (keep != nil && !keep(e.Name())) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return nil, err
		}
		files[p] = f
	}
	return files, nil
}
