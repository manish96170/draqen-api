package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const modulesYAML = "modules:\n- {name: platform, depends: []}\n- {name: m, depends: [platform]}\n- {name: n, depends: [m]}\n- {name: o, depends: [platform]}\n- {name: issues, depends: [platform]}\n- {name: identity, depends: [platform]}\n- {name: planning, depends: [platform]}\n- {name: dashboards, depends: [platform]}\n- {name: analytics, depends: [platform]}\n- {name: collab, depends: [platform]}\n- {name: kb, depends: [platform]}\n"

// lintTree writes a migrations tree and lints it. Keys are `module/version_name.sql`; the header is added unless the body starts with `-- +`.
func lintTree(t *testing.T, files map[string]string) []finding {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "db", "migrations")
	write := func(p, c string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("modules.yaml", modulesYAML)
	for p, body := range files {
		if !strings.HasPrefix(body, "-- +") {
			module, name, _ := strings.Cut(p, "/")
			phase := "expand"
			if strings.Contains(name, ".contract.") {
				phase = "contract"
			}
			body = "-- +module: " + module + "\n-- +phase: " + phase + "\n" + extraHeader(name) + "-- +goose Up\n" + body
		}
		write(p, body)
	}
	out, err := run(root, "")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func extraHeader(name string) string {
	if strings.Contains(name, ".contract.") {
		return "-- +depends: m@20260101000000\n"
	}
	if strings.Contains(name, "_notx") {
		return "-- +notx\n"
	}
	return ""
}

func rules(fs []finding) string {
	var r []string
	for _, f := range fs {
		r = append(r, f.Rule)
	}
	sort.Strings(r)
	return strings.Join(r, ",")
}

func one(t *testing.T, name, body string) []finding {
	t.Helper()
	return lintTree(t, map[string]string{"m/" + name: body})
}
