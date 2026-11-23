package db

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strings"
	"testing"
)

var dsnName = regexp.MustCompile(`(?i)dsn`)

// DSNs never reach an error or a log line (F00 U05 risk): no fmt.Errorf, errors.New or slog call may take an argument that names a DSN.
func TestNoDSNInErrorsOrLogs(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	for _, pkg := range pkgs {
		for name, f := range pkg.Files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			ast.Inspect(f, func(n ast.Node) bool {
				ce, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := ce.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pk, _ := sel.X.(*ast.Ident)
				if pk == nil || (pk.Name != "fmt" && pk.Name != "errors" && pk.Name != "slog" && pk.Name != "log") {
					return true
				}
				calls++
				for _, a := range ce.Args {
					ast.Inspect(a, func(m ast.Node) bool {
						if id, ok := m.(*ast.Ident); ok && dsnName.MatchString(id.Name) {
							t.Errorf("%s: %s passed to %s.%s", fset.Position(id.Pos()), id.Name, pk.Name, sel.Sel.Name)
						}
						return true
					})
				}
				return true
			})
		}
	}
	if calls < 10 {
		t.Fatalf("the scan looked at only %d calls; the test is not scanning", calls)
	}
}

// No session state in any mode (F00 2.2 table, R22): every set_config is transaction-local and no SQL string starts a session SET.
func TestSQLCarriesNoSessionState(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, _ := parser.ParseDir(fset, ".", nil, 0)
	session := regexp.MustCompile(`(?i)^\s*(SET\s|RESET\s|LISTEN\s|PREPARE\s|CREATE\s+TEMP)|WITH\s+HOLD|pg_advisory_lock|set_config\([^)]*,\s*false\)`)
	local := regexp.MustCompile(`(?i)^\s*SET\s+LOCAL\s`)
	seen := 0
	for _, pkg := range pkgs {
		for name, f := range pkg.Files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if bl, ok := n.(*ast.BasicLit); ok && bl.Kind == token.STRING {
					v := strings.Trim(bl.Value, "`\"")
					if strings.Contains(strings.ToUpper(v), "SELECT") {
						seen++
					}
					if session.MatchString(v) && !local.MatchString(v) {
						t.Errorf("%s: session state in %s", fset.Position(bl.Pos()), bl.Value)
					}
				}
				return true
			})
		}
	}
	if seen < 3 {
		t.Fatalf("scanned only %d SQL literals", seen)
	}
}
