package audit_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/audit"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// literals returns the string literals of a source file (comments are not statements).
func literals(t *testing.T, f string) string {
	t.Helper()
	af, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	ast.Inspect(af, func(n ast.Node) bool {
		if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
			b.WriteString(l.Value + "\n")
		}
		return true
	})
	return b.String()
}

func sources(t *testing.T) map[string]string {
	t.Helper()
	m := map[string]string{}
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m[f] = string(b)
	}
	if len(m) < 8 {
		t.Fatalf("scanned only %d source files", len(m))
	}
	return m
}

// The sealer reads no tenant payload (not even by name), takes no sync id and never calls audit.write: the statements are constants in sql.go.
func TestStatementsNameNeitherPayloadsNorSyncIDs(t *testing.T) {
	src := sources(t)
	for f, s := range src {
		lit := literals(t, f)
		for _, banned := range []string{"audit_payloads", "next_sync_id", "audit.write", "session_id", "request_id", "elevation_id", "SELECT *"} {
			if strings.Contains(lit, banned) {
				t.Errorf("%s names %s in a literal", f, banned)
			}
		}
		if strings.Contains(s, "NextSyncID") {
			t.Errorf("%s takes a sync id", f)
		}
	}
	if !strings.Contains(literals(t, "sql.go"), "audit_chain_heads") {
		t.Error("sql.go holds the statements")
	}
}

// Anchors are written through the ObjectStore port only: no cloud SDK, no net/http, no os file access, no wall clock in the package.
func TestOnlyThePortsAreImported(t *testing.T) {
	for f := range sources(t) {
		af, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range af.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			for _, bad := range []string{"aws", "amazon", "net/http", "os", "math/rand", "cloud.google"} {
				if p == bad || strings.Contains(p, "/"+bad+"/") || strings.HasPrefix(p, bad+"/") && bad != "os" {
					t.Errorf("%s imports %s", f, p)
				}
			}
		}
		b, _ := os.ReadFile(f)
		if strings.Contains(string(b), "time.Now(") {
			t.Errorf("%s reads the wall clock", f)
		}
	}
}

// Zero and out-of-range values: nil database, negative or oversize batch, negative limits error; zero takes the documented defaults.
func TestConfigFailsClosedAndDefaults(t *testing.T) {
	for _, c := range []audit.Config{{BatchSize: -1}, {BatchSize: 5001}, {MaxBatches: -1}, {MaxWorkspaces: -1}} {
		if _, err := audit.Normalize(c); err == nil {
			t.Errorf("%+v accepted", c)
		}
	}
	c, err := audit.Normalize(audit.Config{})
	if err != nil || c.BatchSize != 5000 || c.MaxBatches != 20 || c.MaxWorkspaces != 1000 || c.Clock == nil {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := audit.NewSealer(nil, audit.Config{}); err == nil {
		t.Error("nil database accepted")
	}
	if _, err := audit.NewAnchorer(nil, audit.AnchorConfig{Config: audit.Config{Clock: clock.System()}}); err == nil {
		t.Error("nil database and store accepted")
	}
	if _, err := audit.NewAnchorer(nil, audit.AnchorConfig{Retention: -time.Second}); err == nil {
		t.Error("negative retention accepted")
	}
}
