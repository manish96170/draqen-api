package migrate

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func writeTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for p, c := range baseTree() {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, c.Data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func cliFor(st store, out *bytes.Buffer, env map[string]string) CLI {
	return CLI{Getenv: func(k string) string { return env[k] }, Out: out, Clock: clock.Fake(time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)),
		Open: func(context.Context, string) (store, func(), error) { return st, func() {}, nil }}
}

func TestCLIUpStatusAndErrors(t *testing.T) {
	dir, st, out := writeTree(t), newFake(), &bytes.Buffer{}
	c := cliFor(st, out, map[string]string{"DB_MIGRATE_DSN": "x", "APP_RELEASE": "1.0.0"})
	if err := c.Run(context.Background(), []string{"up", "-dir", dir}); err != nil || strings.Count(out.String(), "up ") != 4 {
		t.Fatalf("%v\n%s", err, out)
	}
	out.Reset()
	if err := c.Run(context.Background(), []string{"status", "-dir", dir}); err != nil || strings.Count(out.String(), "applied") != 4 {
		t.Fatalf("%v\n%s", err, out)
	}
	bad := map[string][]string{"no args": nil, "unknown": {"sideways", "-dir", dir}, "down without -yes": {"down", "-dir", dir}, "bad flag": {"up", "-nope"}}
	for name, a := range bad {
		if err := c.Run(context.Background(), a); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	for name, env := range map[string]map[string]string{"no dsn": {"APP_RELEASE": "1.0.0"}, "no release": {"DB_MIGRATE_DSN": "x"}} {
		if err := cliFor(newFake(), out, env).Run(context.Background(), []string{"up", "-dir", dir}); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestCLINewScaffoldsAndKeepsVersionsIncreasing(t *testing.T) {
	dir, out := writeTree(t), &bytes.Buffer{}
	c := cliFor(newFake(), out, nil)
	if err := c.Run(context.Background(), []string{"new", "issues", "add_x", "-dir", dir}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "issues", "20270102030405_add_x.sql"))
	if err != nil || !strings.Contains(string(b), "-- +module: issues") {
		t.Fatalf("%v %s", err, b)
	}
	p := filepath.Join(dir, "issues", "20270102030405_add_x.sql")
	if _, _, err := Load(os.DirFS(dir)); err == nil {
		t.Fatal("an empty scaffold must not load until statements are added")
	}
	if err := os.WriteFile(p, append(b, "SELECT 1;\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(os.DirFS(dir)); err != nil {
		t.Fatalf("a scaffolded expand file must parse: %v", err)
	}
	for name, a := range map[string][]string{
		"same version": {"new", "issues", "again", "-dir", dir}, "unknown module": {"new", "nope", "x", "-dir", dir},
		"bad name": {"new", "issues", "../x", "-dir", dir}, "bad phase": {"new", "issues", "y", "-phase", "x", "-dir", dir}, "missing name": {"new", "issues", "-dir", dir},
	} {
		if err := c.Run(context.Background(), a); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}
