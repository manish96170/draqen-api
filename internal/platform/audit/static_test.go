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

	"github.com/google/uuid"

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
		banned := []string{"audit_payloads", "next_sync_id", "audit.write", "session_id", "request_id", "elevation_id", "SELECT *"}
		for _, b := range banned {
			if b == "audit_payloads" && (f == "verify_sql.go" || f == "verify_payload.go") {
				continue // the verifier's own statement, read as the caller's role; every other file, the sealer's included, must not name it
			}
			if b == "audit.write" && f == "payload_sql.go" {
				continue // the payload writer (U69) calls the definer function and is checked by TestOnlyThePayloadWriterCallsAuditWrite
			}
			if strings.Contains(lit, b) {
				t.Errorf("%s names %s in a literal", f, b)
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

// The payload writer's statement file is the one non-test file that names audit.write, and it names no table: the function is the only way to audit_payloads and
// audit_log, so the redactor in redact.go cannot be bypassed by a second statement in this package.
func TestOnlyThePayloadWriterCallsAuditWrite(t *testing.T) {
	for f := range sources(t) {
		lit := literals(t, f)
		if has := strings.Contains(lit, "audit.write"); has != (f == "payload_sql.go") {
			t.Errorf("%s: names audit.write = %v", f, has)
		}
		if f == "payload_sql.go" {
			for _, tb := range []string{"audit_payloads", "audit_log", "audit_chain_heads", "audit_anchors", "INSERT", "UPDATE", "DELETE"} {
				if strings.Contains(lit, tb) {
					t.Errorf("payload_sql.go names %s", tb)
				}
			}
		}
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

// The anchor key is the UTC hour of the spec (06 12.3), also at month and year boundaries and for a timestamp given in another zone.
func TestAnchorKeyIsTheUTCHour(t *testing.T) {
	ws := uuid.MustParse("0194c0de-0000-7000-8000-000000000001")
	zone := time.FixedZone("x", 5*3600+1800)
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{time.Date(2026, 12, 31, 23, 59, 59, 999999999, time.UTC), "2026/12/31/23"},
		{time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), "2027/01/01/00"},
		{time.Date(2027, 3, 1, 3, 29, 59, 0, zone), "2027/02/28/21"},
		{time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC), "2028/02/29/12"},
	} {
		if got, want := audit.AnchorKey(ws, tc.at), "anchors/"+ws.String()+"/"+tc.want+".json"; got != want {
			t.Errorf("%v: got %s want %s", tc.at, got, want)
		}
	}
}
