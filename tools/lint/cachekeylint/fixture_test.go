package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const tcPath = "github.com/manish96170/draqen-api/internal/platform/tenantcache"

// head is the common prefix of a fixture; line numbers in want count from the first line after it (line 1 = the package clause).
const head = "package svc\n\nimport (\n\t\"fmt\"\n\t\"sync\"\n\n\t\"github.com/google/uuid\"\n\n\t\"" + tcPath + "\"\n)\n\nvar _, _, _, _ = fmt.Sprint, sync.NewCond, uuid.New, tenantcache.Key\n\n"

var lineRE = regexp.MustCompile(`^[^:]+:(\d+): cachekey: ([a-z-]+):`)

func scan(t *testing.T, files map[string]string) ([]string, error) {
	t.Helper()
	root := t.TempDir()
	seedModule(t, root, files)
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

// seedModule makes a fixture root a real module so every import resolves (the lint refuses to pass an unresolved import): a
// go.mod requiring uuid, the repository's go.sum and a copy of the real tenantcache package, unless the fixture supplies its own.
func seedModule(t *testing.T, root string, files map[string]string) {
	t.Helper()
	if _, ok := files["go.mod"]; !ok {
		files["go.mod"] = "module github.com/manish96170/draqen-api" + "\n\ngo 1.24\n"
	}
	files["go.mod"] += "\nrequire github.com/google/uuid v1.6.0\n"
	sum, err := os.ReadFile("../../../go.sum")
	if err != nil {
		t.Fatal(err)
	}
	files["go.sum"] = string(sum)
	for _, n := range []string{"api.go", "doc.go", "key.go"} {
		b, err := os.ReadFile("../../../internal/platform/tenantcache/" + n)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := files["internal/platform/tenantcache/"+n]; !ok {
			files["internal/platform/tenantcache/"+n] = string(b)
		}
	}
}

type tcase struct {
	name string
	src  string
	want []string // "line:rule"
}

func runCases(t *testing.T, cases []tcase) { t.Helper(); runWith(t, nil, cases) }

func runWith(t *testing.T, extra map[string]string, cases []tcase) {
	t.Helper()
	nHead := strings.Count(head, "\n")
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
		var have []string
		for _, g := range got {
			m := lineRE.FindStringSubmatch(g)
			if m == nil {
				have = append(have, g)
				continue
			}
			line := 0
			for _, ch := range m[1] {
				line = line*10 + int(ch-'0')
			}
			if strings.HasPrefix(c.src, "package ") {
				have = append(have, m[1]+":"+m[2])
			} else {
				have = append(have, itoa(line-nHead)+":"+m[2])
			}
		}
		if strings.Join(have, " ") != strings.Join(c.want, " ") {
			t.Errorf("%s: got %q want %q\nfull: %q", c.name, have, c.want, got)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	neg := n < 0
	if neg {
		n = -n
	}
	for ; n > 0; n /= 10 {
		s = string(rune('0'+n%10)) + s
	}
	if neg {
		s = "-" + s
	}
	return s
}
