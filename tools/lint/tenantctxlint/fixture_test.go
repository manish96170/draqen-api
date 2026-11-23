package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const head = `package svc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"

	"example.test/m/internal/platform/reqctx"
	"example.test/m/internal/store"
)

var _, _, _, _, _, _, _, _ = context.Background, json.Marshal, errors.New, http.StatusOK, sync.NewCond, atomic.AddInt32, uuid.New, reqctx.X
var _ = store.X

var cache = map[string]string{}
`

func scan(t *testing.T, files map[string]string) ([]string, error) {
	t.Helper()
	root := t.TempDir()
	for rel, src := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := run(root)
	var s []string
	for _, f := range out {
		s = append(s, f.String())
	}
	return s, err
}

type tcase struct {
	name string
	src  string
	want []string
}

func runCases(t *testing.T, cases []tcase) { t.Helper(); runWith(t, nil, cases) }

func runWith(t *testing.T, extra map[string]string, cases []tcase) {
	t.Helper()
	for _, c := range cases {
		src := c.src
		if !strings.HasPrefix(src, "package ") {
			src = head + src
		}
		files := map[string]string{"internal/svc/x.go": src}
		for k, v := range extra {
			files[k] = v
		}
		got, err := scan(t, files)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: got %q, want %d findings %q", c.name, got, len(c.want), c.want)
			continue
		}
		for i, w := range c.want {
			if !strings.Contains(got[i], w) {
				t.Errorf("%s: finding %d is %q, want it to contain %q", c.name, i, got[i], w)
			}
		}
	}
}

func TestMalformedFailsClosed(t *testing.T) {
	for _, src := range []string{"package svc\nfunc (", "", "not go {{{", "package svc\nvar x = map[string]"} {
		if got, err := scan(t, map[string]string{"internal/svc/x.go": src}); err == nil {
			t.Errorf("malformed %q passed with %q", src, got)
		}
	}
}

func TestOddButParseableDoesNotPanic(t *testing.T) {
	for _, body := range []string{"func f() { cache[0]++ }", "func f() { delete() }", "func f() { clear(nil) }", "func f() { (*cache)[1] = 2 }",
		"func f() { x := &cache; *x = nil }", "func f() { for range cache { } }", "func f() { cache.Store() }", "var v = func() { cache = nil }",
		"func f() { switch { case tier == 1: } }", "func (T) f() { cache[nil] = nil }", "var a, b = f()"} {
		if _, err := scan(t, map[string]string{"internal/svc/x.go": head + body + "\n"}); err != nil {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestOutOfScopeFilesAreSkipped(t *testing.T) {
	bad := "package svc\nvar currentWorkspace string\n"
	got, err := scan(t, map[string]string{"internal/svc/x_test.go": bad, "internal/svc/testdata/a.go": bad, "internal/gen/g.go": bad, "tools/x/y.go": bad})
	if err != nil || len(got) != 0 {
		t.Fatalf("out-of-scope files scanned: %q %v", got, err)
	}
	if got, _ := scan(t, map[string]string{"cmd/server/main.go": bad}); len(got) != 1 {
		t.Fatalf("cmd/ must be scanned: %q", got)
	}
}
