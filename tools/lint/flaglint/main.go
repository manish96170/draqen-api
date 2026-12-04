// Command flaglint guards feature flags (F00 RULE-30, data-model 06 17.1).
// It reads the seed rows `INSERT INTO feature_flags (...) VALUES (...)` of db/migrations/**/*.sql and the
// flags.Service calls in non-test Go code of internal/ and cmd/. Rules:
//   - flag-default-on: a seeded flag is enabled (any PostgreSQL true form); new flags default off. The four
//     operational switches of F00 section 13 are the only exception;
//   - flag-seed: a feature_flags statement the lint cannot parse (insert-select, update, bad timestamp);
//   - flag-expired: expires_at of a seeded flag is before now (the code must be removed);
//   - flag-undefined: Enabled(ctx, key) or Variant(ctx, key, v) names a key no seed row defines, with the
//     key resolved through string constants;
//   - flag-key-nonconst: the key is not a resolvable string constant;
//   - flag-gates-security: a flag condition guards an authz or entitlement call (RULE-30).
//
// Usage: flaglint [-root DIR] [-now RFC3339|YYYY-MM-DD]. Output file:line: rule: message; exit 1 on findings.
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/tools/lint/lintkit"
)

type finding struct {
	File, Rule, Msg string
	Line            int
}

func (f finding) String() string { return fmt.Sprintf("%s:%d: %s: %s", f.File, f.Line, f.Rule, f.Msg) }

// walkHook lets tests change the tree between a directory being listed and opened; nil in production.
var walkHook func(rel string)

func run(root string, now time.Time) ([]finding, error) {
	return lintkit.Stable("flaglint", lintkit.IgnoreGenerated, func(seen lintkit.Seen) ([]finding, error) { return runOnce(root, now, seen) })
}

func runOnce(root string, now time.Time, seen lintkit.Seen) ([]finding, error) {
	var out []finding
	var uses []use
	keys := map[string]bool{}
	consts, err := collectConsts(root, seen)
	if err != nil {
		return nil, err
	}
	err = lintkit.Walk(root, seen, func(p string, d fs.DirEntry, err error) error {
		if walkHook != nil && d.IsDir() {
			r, _ := filepath.Rel(root, p)
			walkHook(filepath.ToSlash(r))
		}
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		switch {
		case strings.HasPrefix(rel, "db/migrations/") && strings.HasSuffix(rel, ".sql"):
			fs, err := checkSeed(root, rel, now, keys)
			out = append(out, fs...)
			return err
		case strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go") && !strings.Contains(rel, "testdata/") &&
			(strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/")) &&
			!strings.HasPrefix(rel, "internal/platform/flags/") && !strings.HasPrefix(rel, "internal/platform/testkit/") && !strings.HasPrefix(rel, "internal/gen/"):
			u, fs, err := scanGo(root, rel, consts)
			uses, out = append(uses, u...), append(out, fs...)
			return err
		}
		return nil
	})
	for _, u := range uses {
		if !keys[u.key] {
			out = append(out, finding{u.file, "flag-undefined", "flag " + u.key + " has no feature_flags seed row", u.line})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out, err
}

func main() {
	root := flag.String("root", ".", "repository root")
	nowS := flag.String("now", "", "today as YYYY-MM-DD (default: system date)")
	flag.Parse()
	now := clock.System().Now()
	if *nowS != "" {
		t, err := parseTime(*nowS)
		if err != nil {
			fmt.Fprintln(os.Stderr, "flaglint: bad -now:", err)
			os.Exit(2)
		}
		now = t
	}
	out, err := run(*root, now)
	if err != nil {
		fmt.Fprintln(os.Stderr, "flaglint:", err)
		os.Exit(2)
	}
	for _, f := range out {
		fmt.Println(f)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}
