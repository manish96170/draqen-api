package lintkit

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func notExist() error { return &fs.PathError{Op: "open", Path: "p", Err: fs.ErrNotExist} }

func TestStableRerunsOnceAndRerunIsAuthoritative(t *testing.T) {
	n := 0
	v, err := Stable("x", nil, func(Seen) (int, error) {
		if n++; n == 1 {
			return 99, notExist()
		}
		return 7, nil
	})
	if err != nil || v != 7 || n != 2 {
		t.Fatalf("v=%d err=%v n=%d", v, err, n)
	}
}

func TestStableSecondVanishFails(t *testing.T) {
	_, err := Stable("x", nil, func(Seen) (int, error) { return 0, notExist() })
	if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "refusing to pass") {
		t.Fatalf("err=%v", err)
	}
}

func TestStableOtherErrorNotRetried(t *testing.T) {
	n := 0
	_, err := Stable("x", nil, func(Seen) (int, error) { n++; return 0, errors.New("boom") })
	if err == nil || n != 1 {
		t.Fatalf("err=%v n=%d", err, n)
	}
}

func TestStableLostPathFails(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "internal", "zbad"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "internal", "gen", "tmp"), 0o755)
	n := 0
	_, err := Stable("x", IgnoreGenerated, func(seen Seen) (int, error) {
		n++
		werr := Walk(root, seen, func(p string, d fs.DirEntry, err error) error { return err })
		if n == 1 {
			_ = os.RemoveAll(filepath.Join(root, "internal", "zbad"))
			_ = os.RemoveAll(filepath.Join(root, "internal", "gen", "tmp"))
			return 0, notExist()
		}
		return 1, werr
	})
	if err == nil || !strings.Contains(err.Error(), "internal/zbad") || strings.Contains(err.Error(), "gen/tmp") {
		t.Fatalf("want lost internal/zbad only, got %v", err)
	}
}

func TestWalkSkipsNodeModules(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"a/x.go", "a/node_modules/b/y.go"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.Dir(p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, p), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	err := Walk(root, Seen{}, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			got = append(got, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil || len(got) != 1 || got[0] != "a/x.go" {
		t.Fatalf("got %v err %v", got, err)
	}
}
