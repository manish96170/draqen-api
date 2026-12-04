package main

import (
	"strings"
	"testing"
)

const allowPath = "tools/lint/lockorderlint/unanalysed.allow"

func has(rules []string, r string) bool {
	return strings.Contains(","+strings.Join(rules, ",")+",", ","+r+",")
}

func TestNothingIsSilentlySkipped(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"type error":                 {"internal/svc/x.go": "package svc\n\nvar x int = \"bad\"\n"},
		"unresolved module import":   {"internal/svc/x.go": "package svc\n\nimport _ \"" + mod + "/internal/missing\"\n"},
		"unresolved external import": {"internal/svc/x.go": "package svc\n\nimport _ \"nowhere/pkg\"\n"},
		"undefined name":             {"internal/svc/x.go": "package svc\n\nfunc F() { undefined() }\n"},
	} {
		if got, err := scan(t, files); err == nil || len(got) != 0 {
			t.Errorf("%s: want a tool error (exit 2) and no finding, got %v (%v)", name, got, err)
		}
	}
	if got, err := scan(t, map[string]string{"internal/svc/x.go": "//go:build never && !never\n\npackage svc\n"}); err != nil || !has(got, "unanalysed") {
		t.Errorf("file no configuration compiles: want an unanalysed finding, got %v (%v)", got, err)
	}
}

func TestAllowEntries(t *testing.T) {
	bad := map[string]string{"internal/svc/x.go": "//go:build never && !never\n\npackage svc\n"}
	with := func(allow string) map[string]string {
		m := map[string]string{allowPath: allow}
		for k, v := range bad {
			m[k] = v
		}
		return m
	}
	if got, err := scan(t, with("file\tinternal/svc/x.go\tfixture compiled by no configuration\n")); err != nil || len(got) != 0 {
		t.Errorf("an entry with a reason acknowledges: %v %v", got, err)
	}
	if _, err := scan(t, with("file\tinternal/svc/x.go\t\n")); err == nil {
		t.Error("an entry without a reason is an error")
	}
	if got, _ := scan(t, with("file\tinternal/other/y.go\ta reason\n")); !has(got, "unanalysed") || !has(got, "unanalysed-allow") {
		t.Errorf("a wrong entry neither acknowledges nor stays quiet: %v", got)
	}
	ok := map[string]string{"internal/svc/x.go": "package svc\n", allowPath: "file\tinternal/svc/x.go\tgone\n"}
	if got, _ := scan(t, ok); !has(got, "unanalysed-allow") {
		t.Errorf("a stale entry is a finding: %v", got)
	}
	ok[allowPath] = "file?\tinternal/svc/x.go\tgenerated code may be absent\n"
	if got, err := scan(t, ok); err != nil || len(got) != 0 {
		t.Errorf("an optional entry may match nothing: %v %v", got, err)
	}
}

const unsafeSeal = sealHead + `_, _ = syncid.NextSyncID(ctx, u.tx, 1); h(ctx, u.tx); return 1, nil }
`

func hFile(tag, body string) string {
	return tag + "package events\n\nimport (\n\t\"context\"\n\n\t\"" + mod + "/internal/platform/db\"\n)\n\n" + body + "\n"
}

const safeH = "func h(context.Context, db.Tx) {}"
const unsafeH = `func h(ctx context.Context, tx db.Tx) { _, _ = tx.Exec(ctx, "SELECT audit.write($1)") }`

// Every combination of the repository's tags and platforms is analysed: a violation in any one of them is found.
func TestBuildConfigurations(t *testing.T) {
	seal := "internal/platform/events/seal.go"
	for name, c := range map[string]struct {
		files map[string]string
		bad   bool
	}{
		"default build alternative": {map[string]string{seal: unsafeSeal, "internal/platform/events/a.go": hFile("//go:build special\n\n", safeH), "internal/platform/events/z.go": hFile("//go:build !special\n\n", unsafeH)}, true},
		"tagged alternative":        {map[string]string{seal: unsafeSeal, "internal/platform/events/a.go": hFile("//go:build special\n\n", unsafeH), "internal/platform/events/z.go": hFile("//go:build !special\n\n", safeH)}, true},
		"windows only":              {map[string]string{seal: unsafeSeal, "internal/platform/events/h_windows.go": hFile("", unsafeH), "internal/platform/events/h_other.go": hFile("//go:build !windows\n\n", safeH)}, true},
		"both safe":                 {map[string]string{seal: unsafeSeal, "internal/platform/events/a.go": hFile("//go:build special\n\n", safeH), "internal/platform/events/z.go": hFile("//go:build !special\n\n", safeH)}, false},
		"tag on a second file":      {map[string]string{seal: unsafeSeal, "internal/platform/events/h.go": hFile("", safeH), "internal/platform/events/x.go": hFile("//go:build special\n\n", "func extra(ctx context.Context, tx db.Tx) { h(ctx, tx) }")}, false},
	} {
		got, err := scan(t, c.files)
		if err != nil || (len(got) > 0) != c.bad {
			t.Errorf("%s: bad=%v got %v (%v)", name, c.bad, got, err)
		}
	}
}

func TestTooManyTagsRefused(t *testing.T) {
	files := map[string]string{}
	for i, tag := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		files["internal/svc/f"+string(rune('a'+i))+".go"] = "//go:build " + tag + "\n\npackage svc\n"
	}
	if _, err := scan(t, files); err == nil {
		t.Error("more tags than the lint combines must refuse, not sample")
	}
}

func TestRecursionAndDefers(t *testing.T) {
	const a, w = `_, _ = syncid.NextSyncID(ctx, u.tx, 1); `, `_, _ = u.tx.Exec(ctx, auditSQL); `
	runSealBad := func(name, body, extra string, bad bool) {
		got, err := scan(t, map[string]string{"internal/platform/events/seal.go": sealHead + body + "\n}\n" + extra})
		if err != nil || (len(got) > 0) != bad {
			t.Errorf("%s: bad=%v got %v (%v)", name, bad, got, err)
		}
	}
	runSealBad("recursive allocation", `rec(ctx, u.tx, 3); return 1, nil`, `func rec(ctx context.Context, tx db.Tx, n int) { if n > 0 { rec(ctx, tx, n-1) }; _, _ = syncid.NextSyncID(ctx, tx, 1) }`, true)
	runSealBad("recursive audit then allocation", `rec(ctx, u.tx, 3); return 1, nil`, `func rec(ctx context.Context, tx db.Tx, n int) { if n > 0 { rec(ctx, tx, n-1) }; _, _ = tx.Exec(ctx, auditSQL); _, _ = syncid.NextSyncID(ctx, tx, 1) }`, true)
	runSealBad("recursion without statements", `rec(3); `+w+`return 1, nil`, `func rec(n int) { if n > 0 { rec(n - 1) } }`, false)
	runSealBad("defer in a loop, allocation deferred last", `for i := 0; i < 2; i++ { defer func() { `+w+`}() }; defer func() { `+a+`}(); return 1, nil`, "", true)
	runSealBad("defer in a switch arm", `switch ctx { case nil: defer func() { `+w+`}() }; defer func() { `+a+`}(); return 1, nil`, "", true)
	runSealBad("allocation deferred first", `defer func() { `+a+`}(); switch ctx { case nil: defer func() { `+w+`}() }; return 1, nil`, "", false)
	runSealBad("non-recovering panic with deferred audit", `defer func() { `+w+`}(); `+a+`panic("x")`, "", true)
	runSealBad("recover in a callee, audit after", `func() { defer func() { _ = recover() }(); if ctx == nil { panic("x") }; `+a+`}(); `+w+`return 1, nil`, "", true)
	runSealBad("recover in a deferred named function", `func() { defer rcv(); `+a+`panic("x") }(); `+w+`return 1, nil`, `func rcv() { _ = recover() }`, true)
}
