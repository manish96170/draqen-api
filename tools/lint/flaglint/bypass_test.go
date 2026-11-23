package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, files map[string]string, now time.Time) []string {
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
	out, err := run(root, now)
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, f := range out {
		s = append(s, f.String())
	}
	return s
}

const sql = "db/migrations/config/0001.sql"

func seed(vals string) map[string]string {
	return map[string]string{sql: "INSERT INTO feature_flags (key, is_enabled, expires_at) VALUES " + vals + ";\n"}
}

func has(got []string, sub string) bool { return strings.Contains(strings.Join(got, "\n"), sub) }

func TestM07PostgresTrueForms(t *testing.T) {
	for _, v := range []string{"'t'", "'yes'", "'on'", "'1'", "TRUE::boolean", "CAST('true' AS boolean)", "'True'"} {
		got := fixture(t, seed("('issues.new', "+v+", NULL)"), time.Now())
		if !has(got, "flag-default-on") {
			t.Fatalf("enabled form %s not flagged: %q", v, got)
		}
	}
}

func TestM07UnapprovedPlatformKey(t *testing.T) {
	got := fixture(t, seed("('platform.anything', true, NULL)"), time.Now())
	if !has(got, "flag-default-on") {
		t.Fatalf("unapproved platform.* key exempted: %q", got)
	}
	got = fixture(t, seed("('platform.ratelimit_enforce', true, NULL)"), time.Now())
	if has(got, "flag-default-on") {
		t.Fatalf("documented operational switch flagged: %q", got)
	}
}

func TestM07UnsupportedFormFailsClosed(t *testing.T) {
	files := map[string]string{sql: "INSERT INTO feature_flags (key, is_enabled) SELECT 'a.b', true;\n"}
	if got := fixture(t, files, time.Now()); !has(got, "flag-seed") {
		t.Fatalf("insert-select not rejected: %q", got)
	}
}

func goSrc(body string) map[string]string {
	m := seed("('known.flag', false, NULL)")
	m["internal/issues/service_x.go"] = "package issues\nconst Known = \"known.flag\"\nconst Unseeded = \"nope.flag\"\nfunc f(flags F, key string) {\n" + body + "\n}\n"
	return m
}

func TestM08RuntimeKey(t *testing.T) {
	if got := fixture(t, goSrc("_ = flags.Enabled(ctx, key)"), time.Now()); !has(got, "flag-key-nonconst") {
		t.Fatalf("runtime key accepted: %q", got)
	}
}

func TestM08ConstIdentResolved(t *testing.T) {
	if got := fixture(t, goSrc("_ = flags.Enabled(ctx, Unseeded)"), time.Now()); !has(got, "flag-undefined") {
		t.Fatalf("constant identifier not checked against seeds: %q", got)
	}
	if got := fixture(t, goSrc("_ = flags.Enabled(ctx, Known)"), time.Now()); len(got) != 0 {
		t.Fatalf("seeded constant flagged: %q", got)
	}
}

func TestM08UnrelatedEnabled(t *testing.T) {
	if got := fixture(t, goSrc("_ = log.Enabled(ctx, \"trace\")"), time.Now()); len(got) != 0 {
		t.Fatalf("log.Enabled flagged: %q", got)
	}
}

func TestM09FlagGatesSecurity(t *testing.T) {
	body := "if flags.Enabled(ctx, \"known.flag\") { _ = auth.Require(ctx, a, \"issue.read\", sc, true) }"
	if got := fixture(t, goSrc(body), time.Now()); !has(got, "flag-gates-security") {
		t.Fatalf("flag-gated authz not flagged: %q", got)
	}
	if got := fixture(t, goSrc("if flags.Enabled(ctx, \"known.flag\") { render() }"), time.Now()); len(got) != 0 {
		t.Fatalf("unrelated flag use flagged: %q", got)
	}
}

func TestN01ExpiryInstant(t *testing.T) {
	files := seed("('a.b', false, '2026-11-23T23:59:59Z')")
	if got := fixture(t, files, time.Date(2026, 11, 23, 11, 54, 0, 0, time.UTC)); has(got, "flag-expired") {
		t.Fatalf("flag flagged before its expiry instant: %q", got)
	}
	if got := fixture(t, files, time.Date(2026, 11, 24, 0, 0, 1, 0, time.UTC)); !has(got, "flag-expired") {
		t.Fatalf("flag not flagged after expiry: %q", got)
	}
}
