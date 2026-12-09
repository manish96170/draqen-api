// Command migrationlint guards db/migrations (F00 RULE-21, 8.6; ci-cd section 7).
//
// Rules (output `file:line: rule: message`): file, module and phase headers must be valid and match folder and file name;
// expand files refuse DROP, RENAME, type changes, SET NOT NULL (a contract change), TRUNCATE, LOCK, plain CREATE INDEX on
// existing tables, volatile defaults, ADD CONSTRAINT without NOT VALID and UPDATE/DELETE without WHERE; every file must load as the
// runner loads it (duplicate versions fail); role creation and grants follow the closed DEC-1 matrix; function bodies and calls are
// analysed fail-closed; timeouts must be positive; every table with workspace_id needs ENABLE and FORCE ROW
// LEVEL SECURITY, a policy on workspace_id, UNIQUE (workspace_id, id) and composite foreign keys to tenant tables; partitioned
// tables must be registered in partition_registry; a foreign key must point to the same module, platform or a declared
// dependency that runs earlier, and platform files reference only platform tables (fk-module-order); `-base REF` also refuses edited, removed or out-of-order merged files.
//
// There is no pg_query_go (cgo): statements are classified by a conservative tokenizer (internal/platform/migrate/sqlscan) and
// any statement it cannot classify is a finding, never a pass.
//
// Usage: migrationlint [-root DIR] [-base REF]. Exit 1 on findings, 2 on a tool error.
package main

import (
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/migrate/sqlscan"
)

type item struct {
	rel string
	f   migrate.File
	res sqlscan.Result
}

func main() {
	root := flag.String("root", ".", "repository root")
	base := flag.String("base", "", "git ref of the merged branch (for example origin/main); enables the merged-file rules")
	flag.Parse()
	requireGrantBlock = true
	out, err := run(*root, *base)
	if err != nil {
		fmt.Fprintln(os.Stderr, "migrationlint:", err)
		os.Exit(2)
	}
	for _, f := range out {
		fmt.Println(f)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}

func run(root, base string) ([]finding, error) {
	dir := path.Join(root, "db", "migrations")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Clean(path.Join(dir, migrate.ModulesFile)))
	if err != nil {
		return nil, err
	}
	mods, err := migrate.LoadModules(data)
	if err != nil {
		return []finding{{"db/migrations/modules.yaml", 1, "modules", err.Error()}}, nil
	}
	var out []finding
	var items []item
	known := map[string]bool{migrate.ModulesFile: true}
	for _, m := range mods {
		known[m.Name] = true
		its, fs, err := loadModule(dir, m.Name)
		if err != nil {
			return nil, err
		}
		items, out = append(items, its...), append(out, fs...)
	}
	for _, e := range ents {
		if !known[e.Name()] {
			out = append(out, finding{"db/migrations/" + e.Name(), 1, "unknown-module", "not a module listed in modules.yaml"})
		}
	}
	if _, _, err := migrate.Load(os.DirFS(dir)); err != nil && !hasRule(out, "file") {
		out = append(out, finding{"db/migrations", 1, "load", err.Error()})
	}
	defined := definedIn(items)
	ts := newTenants()
	for _, it := range items {
		out = append(out, checkStmts(it.rel, it.f, it.res, defined)...)
		for _, st := range it.res.Stmts {
			if info, ok := classify(st); ok && st.Section == "up" {
				ts.feed(it.rel, st, info)
			}
		}
	}
	out = append(out, ts.finish()...)
	out = append(out, fkOrder(items, mods)...)
	if base != "" {
		g, err := gitFindings(root, base)
		if err != nil {
			return nil, err
		}
		out = append(out, g...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return a.File < b.File || a.File == b.File && (a.Line < b.Line || a.Line == b.Line && a.Rule < b.Rule)
	})
	return out, nil
}

func definedIn(items []item) map[string]bool {
	defined := map[string]bool{}
	for _, it := range items {
		for _, st := range it.res.Stmts {
			definedFuncs(st.Toks, defined)
		}
	}
	return defined
}

func hasRule(fs []finding, rule string) bool {
	for _, f := range fs {
		if f.Rule == rule {
			return true
		}
	}
	return false
}

func loadModule(dir, module string) ([]item, []finding, error) {
	ents, err := os.ReadDir(path.Join(dir, module))
	if os.IsNotExist(err) {
		return nil, nil, nil
	} else if err != nil {
		return nil, nil, err
	}
	var items []item
	var out []finding
	for _, e := range ents {
		rel := "db/migrations/" + module + "/" + e.Name()
		if e.Name() == ".gitkeep" && !e.IsDir() {
			continue
		}
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			out = append(out, finding{rel, 1, "stray-file", "only .sql migration files belong here"})
			continue
		}
		b, err := os.ReadFile(filepath.Clean(path.Join(dir, module, e.Name())))
		if err != nil {
			return nil, nil, err
		}
		f, err := migrate.ParseFile(module, e.Name(), b)
		if err != nil {
			out = append(out, finding{rel, 1, "file", err.Error()})
			continue
		}
		res, err := sqlscan.Scan(string(b))
		if err != nil {
			out = append(out, finding{rel, 1, "file", err.Error()})
			continue
		}
		items = append(items, item{rel, f, res})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].f.Version < items[j].f.Version })
	return items, out, nil
}
