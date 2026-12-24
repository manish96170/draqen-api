package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every obs row of the real allow file names a function that exists, has a reason, and whose own body has no direct Lock, database or transaction selector call. This proves only that AST property, not that caller-supplied callbacks (String, Code) take no lock.
func TestObsAllowRowsHaveNoDirectLockCalls(t *testing.T) {
	b, err := os.ReadFile("../../../" + allowPath)
	if err != nil {
		t.Fatal(err)
	}
	pkg := mod + "/internal/platform/obs."
	want := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 || !strings.HasPrefix(f[0], "function") || !strings.HasPrefix(f[1], pkg) {
			continue
		}
		if strings.TrimSpace(f[2]) == "" {
			t.Errorf("%s has no reason", f[1])
		}
		want[strings.TrimSuffix(strings.TrimPrefix(f[1], pkg), " closure")] = false
	}
	for _, n := range []string{"redactValue", "redactReflect", "errSummary", "safeText", "redactEntry", "redactField", "HashEmail", "RedactString", "redactJSONText"} {
		if _, ok := want[n]; !ok {
			t.Errorf("allow file lacks a row for obs.%s", n)
		}
	}
	files, _ := filepath.Glob("../../../internal/platform/obs/*.go")
	fset := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv != nil || fd.Body == nil {
				continue
			}
			if _, listed := want[fd.Name.Name]; !listed {
				continue
			}
			want[fd.Name.Name] = true
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok {
					switch sel.Sel.Name {
					case "Lock", "RLock", "Unlock", "RUnlock", "Exec", "Query", "QueryRow", "Begin":
						t.Errorf("obs.%s calls %s: direct lock or database call in an allow-listed function: a real lock-order candidate", fd.Name.Name, sel.Sel.Name)
					}
				}
				return true
			})
		}
	}
	for n, found := range want {
		if !found {
			t.Errorf("allow row names obs.%s, which does not exist", n)
		}
	}
}
