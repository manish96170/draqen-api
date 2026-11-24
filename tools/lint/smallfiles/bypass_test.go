package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, files map[string]string, allow string) ([]string, error) {
	t.Helper()
	root := t.TempDir()
	if allow != "" {
		files["smallfiles.allow"] = allow
	}
	for rel, src := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	al, err := loadAllow(root, "smallfiles.allow")
	if err != nil {
		return nil, err
	}
	fs, err := collect(root)
	if err != nil {
		return nil, err
	}
	var s []string
	for _, f := range fs {
		for _, v := range checkFile(root, f, al) {
			s = append(s, v.String())
		}
	}
	return s, nil
}

func TestM10NonSelectorParamNoPanic(t *testing.T) {
	src := "package issues\nfunc Helper(a int, b int) {}\n"
	if got, err := fixture(t, map[string]string{"internal/issues/handler_x.go": src}, ""); err != nil || len(got) != 0 {
		t.Fatalf("err=%v %q", err, got)
	}
}

func TestM13AliasedHandlers(t *testing.T) {
	src := "package issues\nimport (\n\tc \"context\"\n\tr \"x/internal/platform/router\"\n)\nfunc First(c.Context, *r.Request) {}\nfunc Second(c.Context, *r.Request) {}\n"
	src = strings.ReplaceAll(src, "(c.Context, *r.Request)", "(ctx c.Context, req *r.Request)")
	got, _ := fixture(t, map[string]string{"internal/issues/handler_x.go": src}, "")
	if len(got) != 1 || !strings.Contains(got[0], "one-handler") {
		t.Fatalf("aliased second handler not flagged: %q", got)
	}
}

func big() string { return "package issues\n" + strings.Repeat("var x = 1\n", 160) }

func TestM11BlankMetadata(t *testing.T) {
	const f = "internal/issues/service_long.go"
	for _, row := range []string{f + " | reason: | owner:", f + " | reason: r | owner: o", f + " | reason: r | owner: | findings: 1"} {
		got, err := fixture(t, map[string]string{f: big()}, row+"\n")
		if err == nil && len(got) == 0 {
			t.Fatalf("row %q hides the finding without error", row)
		}
	}
}

func TestM11CapAndDuplicate(t *testing.T) {
	const f = "internal/issues/service_long.go"
	row := f + " | reason: r | owner: o | findings: 1 | expires: 2999-01-01\n"
	if got, err := fixture(t, map[string]string{f: big()}, row); err != nil || len(got) != 0 {
		t.Fatalf("approved row must hide its finding: err=%v %q", err, got)
	}
	if _, err := fixture(t, map[string]string{f: big()}, row+row); err == nil {
		t.Fatal("duplicate row accepted")
	}
}
