package partitions

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The drop job decides on the database time only. No production file may hold an override of that time, a switch of the skew guard, or a fake clock.
var forbiddenClockHook = regexp.MustCompile(`(?i)^(testnow|nowoverride|disableskew|skipskew|noskew|maxskew\w+|skewoff)$`)

func TestNoProductionCodeCanOverrideTheDatabaseTimeOrTheSkewGuard(t *testing.T) {
	fset := token.NewFileSet()
	checked := 0
	for _, dir := range []string{".", "../migrate", "../../../cmd"} {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && p != dir && dir == "." {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(fset, p, nil, 0)
			if err != nil {
				return err
			}
			checked++
			ast.Inspect(f, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.Ident:
					if forbiddenClockHook.MatchString(x.Name) {
						t.Errorf("%s: identifier %s overrides the database time or the skew guard", fset.Position(x.Pos()), x.Name)
					}
				case *ast.Field:
					for _, nm := range x.Names {
						if nm.Name == "MaxSkew" {
							t.Errorf("%s: field MaxSkew would let a caller loosen the skew guard", fset.Position(nm.Pos()))
						}
					}
				case *ast.SelectorExpr:
					if id, ok := x.X.(*ast.Ident); ok && id.Name == "clock" && (x.Sel.Name == "FakeClock" || x.Sel.Name == "Fake") {
						t.Errorf("%s: production code must not build or recognise a fake clock", fset.Position(x.Pos()))
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if checked < 20 {
		t.Fatalf("scanned only %d files: the scan is not looking at the packages", checked)
	}
}
