package typedkit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Every ReviewedStartup row needs a reason, owner and a future expiry, and must name a function that still exists (a stale row fails).
func TestReviewedStartupRows(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	if len(ReviewedStartup) == 0 {
		t.Fatal("no rows checked")
	}
	for key, r := range ReviewedStartup {
		if r.Reason == "" || r.Owner == "" {
			t.Errorf("%s: reason and owner are mandatory", key)
		}
		exp, err := time.Parse("2006-01-02", r.Expires)
		if err != nil || !time.Now().Before(exp.AddDate(0, 0, 1)) {
			t.Errorf("%s: expires %q is missing, malformed or past: fix the code and drop the row, or renew it", key, r.Expires)
		}
		dot := strings.LastIndex(key, ".")
		if dot < 0 || !declared(t, filepath.Join(root, filepath.FromSlash(key[:dot])), key[dot+1:]) {
			t.Errorf("%s: stale row, no such top-level function", key)
		}
	}
}

func declared(t *testing.T, dir, name string) bool {
	t.Helper()
	pkgs, err := parser.ParseDir(token.NewFileSet(), dir, func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pkgs {
		for _, f := range p.Files {
			for _, d := range f.Decls {
				if fd, ok := funcName(d); ok && fd == name {
					return true
				}
			}
		}
	}
	return false
}

func funcName(d ast.Decl) (string, bool) {
	fd, ok := d.(*ast.FuncDecl)
	if !ok || fd.Recv != nil {
		return "", false
	}
	return fd.Name.Name, true
}
