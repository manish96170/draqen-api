package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const badSrc = "package zbad\n\nfunc f(ctx context.Context, fl flags.Service) {\n\t_ = fl.Enabled(ctx, \"missing.flag\")\n}\n"

func vanishRoot(t *testing.T) string {
	root := t.TempDir()
	files := map[string]string{
		"internal/zbad/bad.go": badSrc,
		"internal/ok/ok.go":    "package ok\n",
		sql:                    "INSERT INTO feature_flags (key, is_enabled, expires_at) VALUES ('a.b', false, NULL);\n",
	}
	for rel, src := range files {
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(src), 0o644)
	}
	return root
}

func TestRealViolationDirVanishesMidWalkIsNeverClean(t *testing.T) {
	root := vanishRoot(t)
	if got, err := run(root, time.Now()); err != nil || len(got) != 1 {
		t.Fatalf("baseline want one finding, got %v %v", got, err)
	}
	vanishRoot2 := vanishRoot(t)
	once := false
	walkHook = func(rel string) {
		if rel == "internal/zbad" && !once {
			once = true
			_ = os.RemoveAll(filepath.Join(vanishRoot2, rel))
		}
	}
	defer func() { walkHook = nil }()
	got, err := run(vanishRoot2, time.Now())
	if err == nil {
		t.Fatalf("a run whose violating package vanished must fail closed, got clean %v", got)
	}
	if !strings.Contains(err.Error(), "internal/zbad") {
		t.Fatalf("error should name the vanished path: %v", err)
	}
}

func TestTransientGeneratedDirVanishingIsRecovered(t *testing.T) {
	root := vanishRoot(t)
	tmp := filepath.Join(root, "internal/gen/permcattmp1")
	_ = os.MkdirAll(tmp, 0o755)
	_ = os.WriteFile(filepath.Join(tmp, "a.go"), []byte("package x\n"), 0o644)
	once := false
	walkHook = func(rel string) {
		if rel == "internal/gen/permcattmp1" && !once {
			once = true
			_ = os.RemoveAll(tmp)
		}
	}
	defer func() { walkHook = nil }()
	got, err := run(root, time.Now())
	if err != nil || len(got) != 1 || !strings.Contains(got[0].String(), "flag-undefined") {
		t.Fatalf("rerun must keep the real finding, got %v %v", got, err)
	}
}
