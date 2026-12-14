package obs

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func goldenLines(l *slog.Logger) {
	l.Info("request", FieldMethod, "GET", FieldStatus, 200, FieldDurationMS, 12, FieldBytesOut, 512, FieldCostUnits, 1.5, FieldRateRemain, 99,
		FieldAPIKeyID, "key-1", FieldDBMS, 3, FieldDBQueries, 2, FieldDBPoolWaitMS, 0, FieldAuthzMS, 1, FieldErrorCode, "not_found", FieldReplay, true)
	l.Debug("job", append(WorkerAttrs("events", "issue.created", "retry", 2), FieldEventID, "ev-1", FieldJobID, "job-1", FieldKind, "relay",
		FieldBatchSize, 10, FieldLagMS, 250, FieldHandler, "notify")...)
	l.Warn("tick", FieldTick, "relay", FieldTickOutcome, "ok", FieldRowsClaimed, 4)
	l.Error("failed", FieldErrorType, "timeout", FieldError, errors.New("boom"), FieldStack, "main.go:1 secret-looking frame")
}

func TestLogGolden(t *testing.T) {
	var b bytes.Buffer
	goldenLines(newObs(t, &b, WithLevel(Full)).Logger(goldenCtx()))
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenPath, b.Bytes(), 0o644); err != nil { //nolint:gosec // G306: test fixture
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != string(want) {
		t.Fatalf("log golden mismatch (UPDATE_GOLDEN=1 to refresh)\ngot:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestEveryFieldInGolden(t *testing.T) {
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(want)), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatal(err)
		}
		for k := range m {
			seen[k] = true
		}
	}
	for _, f := range AllFields {
		if !seen[f] {
			t.Errorf("field %q is not in any golden line", f)
		}
	}
}

func TestAllFieldsComplete(t *testing.T) {
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, "fields.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	in := map[string]bool{}
	for _, f := range AllFields {
		in[f] = true
	}
	n := 0
	for _, d := range file.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			if len(vs.Names) == 1 && strings.HasPrefix(vs.Names[0].Name, "Field") {
				n++
				v, _ := strconv.Unquote(vs.Values[0].(*ast.BasicLit).Value)
				if !in[v] {
					t.Errorf("%s = %q missing from AllFields", vs.Names[0].Name, v)
				}
			}
		}
	}
	if n != len(AllFields) {
		t.Errorf("%d Field constants, %d AllFields entries", n, len(AllFields))
	}
}
