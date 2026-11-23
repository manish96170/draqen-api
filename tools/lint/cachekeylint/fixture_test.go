package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const head = `package svc

import (
	"fmt"

	"github.com/google/uuid"

	"example.test/m/internal/platform/tenantcache"
)

var _, _, _ = fmt.Sprint, uuid.New, tenantcache.Key

type Cache struct{}

func (c *Cache) Get(k string)       {}
func (c *Cache) Set(k, v string)    {}
func (c *Cache) Warm(k string)      {}

var cache = &Cache{}
var userCache = map[string]string{}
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

func runCases(t *testing.T, cases []tcase) {
	t.Helper()
	for _, c := range cases {
		src := c.src
		if !strings.HasPrefix(src, "package ") {
			src = head + src
		}
		got, err := scan(t, map[string]string{"internal/svc/x.go": src})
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
	for _, src := range []string{"package svc\nfunc (", "", "not go at all {{{", "package svc\nvar x = cache.Get("} {
		got, err := scan(t, map[string]string{"internal/svc/x.go": src})
		if err == nil {
			t.Errorf("malformed %q passed with %q", src, got)
		}
	}
}

func TestOddButParseableDoesNotPanic(t *testing.T) {
	for _, body := range []string{"func f() { cache.Get() }", "func f() { cache.Get(nil) }", "func f() { cache.Get(func() {}) }",
		"func f() { cache[0] = 1 }", "func f() { var x = cache; x.Get(x) }", "func f(k string) { delete(cache) }",
		"func f() { for range cache {} }", "func f(g func(string)) { g(cache) }", "var v = cache.Get"} {
		if _, err := scan(t, map[string]string{"internal/svc/x.go": head + body + "\n"}); err != nil {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestOutOfScopeFilesAreSkipped(t *testing.T) {
	bad := head + "func f() { cache.Get(\"raw\") }\n"
	got, err := scan(t, map[string]string{"internal/svc/x_test.go": bad, "internal/svc/testdata/a.go": bad,
		"internal/platform/tenantcache/k.go": bad, "internal/gen/g.go": bad, "tools/x/y.go": bad})
	if err != nil || len(got) != 0 {
		t.Fatalf("out-of-scope files scanned: %q %v", got, err)
	}
	if got, _ := scan(t, map[string]string{"cmd/server/main.go": bad}); len(got) != 1 {
		t.Fatalf("cmd/ must be scanned: %q", got)
	}
}
