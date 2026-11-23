// Command visibilitylint fails when a list, get, count or search query in internal/**/repo_*.go reads
// an entity registered in internal/platform/visibility/entities.yaml without calling Composer.Compose
// in the same function (F00 2.2 platform/visibility conformance, ADR-008).
//
// Registry format (unknown fields are rejected, a bad registry exits 2):
//
//	version: 1
//	entities:
//	  - {entity: issue, atom: issue.read, tables: [issues]}
//
// A query string may carry `-- visibility:exempt <reason>` (reason required) to opt out.
// A missing registry means no entity is registered yet; -require-registry turns that into an error.
//
// Usage: visibilitylint [-root DIR] [-entities FILE] [-require-registry]. Exit 1 on findings.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type entity struct {
	Entity string   `yaml:"entity"`
	Atom   string   `yaml:"atom"`
	Tables []string `yaml:"tables"`
}

type registry struct {
	Version  int      `yaml:"version"`
	Entities []entity `yaml:"entities"`
}

// finding is rendered as `file:line: visibility: message`.
type finding = string

var (
	atomRe   = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$`)
	selectRe = regexp.MustCompile(`(?i)\bselect\b`)
	exempt   = regexp.MustCompile(`--\s*visibility:exempt\s+\S`)
)

// loadRegistry returns table (lower case) -> entity name; ok is false when the file is absent.
func loadRegistry(path string) (tables map[string]string, ok bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			err = nil
		}
		return nil, false, err
	}
	var r registry
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&r); err != nil {
		return nil, true, fmt.Errorf("%s: %w", path, err)
	}
	names, tables := map[string]bool{}, map[string]string{}
	if r.Version != 1 {
		return nil, true, fmt.Errorf("%s: version must be 1", path)
	}
	for _, e := range r.Entities {
		if e.Entity == "" || names[e.Entity] || !atomRe.MatchString(e.Atom) || len(e.Tables) == 0 {
			return nil, true, fmt.Errorf("%s: entity %q needs a unique name, a dotted atom and tables", path, e.Entity)
		}
		names[e.Entity] = true
		for _, t := range e.Tables {
			t = strings.ToLower(t)
			if prev, dup := tables[t]; dup || t == "" {
				return nil, true, fmt.Errorf("%s: table %q already registered by %q", path, t, prev)
			}
			tables[t] = e.Entity
		}
	}
	return tables, true, nil
}

func checkFile(root, rel string, re *regexp.Regexp, tables map[string]string) ([]finding, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join(root, rel), nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var out []finding
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		composes, hit := false, ""
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Compose" {
					composes = true
				}
			case *ast.BasicLit:
				s, err := strconv.Unquote(x.Value)
				if x.Kind != token.STRING || err != nil || !selectRe.MatchString(s) || exempt.MatchString(s) {
					return true
				}
				if m := re.FindStringSubmatch(s); m != nil && hit == "" {
					hit = strings.ToLower(m[2])
				}
			}
			return true
		})
		if hit != "" && !composes {
			out = append(out, fmt.Sprintf("%s:%d: visibility: %s reads %s table %s without Composer.Compose",
				rel, fset.Position(fn.Pos()).Line, fn.Name.Name, tables[hit], hit))
		}
	}
	return out, nil
}

func run(root, entities string, require bool) ([]finding, error) {
	tables, ok, err := loadRegistry(filepath.Join(root, entities))
	if err != nil {
		return nil, err
	}
	if !ok && require {
		return nil, fmt.Errorf("%s not found", entities)
	} else if len(tables) == 0 {
		return nil, nil
	}
	var names []string
	for t := range tables {
		names = append(names, regexp.QuoteMeta(t))
	}
	re := regexp.MustCompile(`(?i)\b(from|join)\s+(?:\w+\.)?(` + strings.Join(names, "|") + `)\b`)
	var out []finding
	err = filepath.WalkDir(filepath.Join(root, "internal"), func(p string, d fs.DirEntry, err error) error {
		base := filepath.Base(p)
		if err != nil || d.IsDir() || !strings.HasPrefix(base, "repo_") || !strings.HasSuffix(base, ".go") || strings.HasSuffix(base, "_test.go") || strings.Contains(filepath.ToSlash(p), "/testdata/") {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		fs, err := checkFile(root, filepath.ToSlash(rel), re, tables)
		out = append(out, fs...)
		return err
	})
	sort.Strings(out)
	return out, err
}

func main() {
	root := flag.String("root", ".", "repository root")
	ent := flag.String("entities", "internal/platform/visibility/entities.yaml", "registry (relative to root)")
	require := flag.Bool("require-registry", false, "fail when the registry file is missing")
	flag.Parse()
	out, err := run(*root, *ent, *require)
	if err != nil {
		fmt.Fprintln(os.Stderr, "visibilitylint:", err)
		os.Exit(2)
	}
	for _, f := range out {
		fmt.Println(f)
	}
	if len(out) > 0 {
		os.Exit(1)
	}
}
