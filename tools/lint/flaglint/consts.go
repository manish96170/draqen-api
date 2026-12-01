package main

import (
	"go/ast"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

// collectConsts maps every package-level string constant of non-test Go code to its value; a name declared
// with two values maps to "" so it is never trusted.
func collectConsts(root string, seen lintkit.Seen) (map[string]string, error) {
	out := map[string]string{}
	err := lintkit.Walk(root, seen, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(root, p)
		if err != nil || d.IsDir() || !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return err
		}
		_, file, err := lintkit.Parse(root, filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		for _, d := range file.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.CONST {
				continue
			}
			for _, sp := range g.Specs {
				v := sp.(*ast.ValueSpec)
				for i, n := range v.Names {
					if i >= len(v.Values) {
						continue
					}
					s := ""
					if l, ok := v.Values[i].(*ast.BasicLit); ok && l.Kind == token.STRING {
						s, _ = strconv.Unquote(l.Value)
					}
					if prev, dup := out[n.Name]; dup && prev != s {
						s = ""
					}
					out[n.Name] = s
				}
			}
		}
		return nil
	})
	return out, err
}
