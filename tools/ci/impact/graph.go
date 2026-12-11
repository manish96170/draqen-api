package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"path"
	"sort"
	"strings"
)

// tagSets are the build tag sets the module is listed under. A file excluded by a tag set still imports packages, so the
// dependency edges are the union over all of them. A new build tag used by a test needs a row here.
var tagSets = []string{"", "dbtest,eventcat", "ops", "integration", "s3emu", "red"}

// Graph is the package graph of the module. Package names are slash paths relative to the module root.
type Graph struct {
	All     map[string]bool     // every package under any tag set
	Default map[string]bool     // packages that `go test ./...` runs (no tags)
	Rev     map[string][]string // package -> packages that import it (tests included)
}

// NewGraph returns an empty graph.
func NewGraph() *Graph {
	return &Graph{All: map[string]bool{}, Default: map[string]bool{}, Rev: map[string][]string{}}
}

type listedPkg struct {
	ImportPath                         string
	Dir                                string
	Imports, TestImports, XTestImports []string
	Error                              *struct{ Err string }
	DepsErrors                         []struct{ Err string }
}

// LoadGraph runs go list in root for every tag set. Any package error is returned: the caller then runs everything.
func LoadGraph(root string) (*Graph, error) {
	mod, err := run(root, "go", "list", "-m")
	if err != nil {
		return nil, err
	}
	module := strings.TrimSpace(mod)
	g := NewGraph()
	for _, tags := range tagSets {
		args := []string{"list", "-e", "-json=ImportPath,Dir,Imports,TestImports,XTestImports,Error,DepsErrors"}
		if tags != "" {
			args = append(args, "-tags", tags)
		}
		out, err := run(root, "go", append(args, "./...")...)
		if err != nil {
			return nil, err
		}
		pkgs, err := decode(out)
		if err != nil {
			return nil, err
		}
		for _, p := range pkgs {
			if p.Error != nil || len(p.DepsErrors) > 0 {
				return nil, fmt.Errorf("go list -tags %q: package %s does not load", tags, p.ImportPath)
			}
			g.add(module, p, tags == "")
		}
	}
	return g, nil
}

func decode(out string) ([]listedPkg, error) {
	var pkgs []listedPkg
	dec := json.NewDecoder(strings.NewReader(out))
	for dec.More() {
		var p listedPkg
		if err := dec.Decode(&p); err != nil {
			return nil, err
		}
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}

func rel(module, importPath string) (string, bool) {
	if importPath == module {
		return ".", true
	}
	r, ok := strings.CutPrefix(importPath, module+"/")
	return r, ok
}

func (g *Graph) add(module string, p listedPkg, isDefault bool) {
	from, ok := rel(module, p.ImportPath)
	if !ok {
		return
	}
	g.All[from] = true
	if isDefault {
		g.Default[from] = true
	}
	for _, list := range [][]string{p.Imports, p.TestImports, p.XTestImports} {
		for _, imp := range list {
			if to, ok := rel(module, imp); ok {
				g.AddEdge(from, to)
			}
		}
	}
}

// AddEdge records that from imports to.
func (g *Graph) AddEdge(from, to string) {
	for _, r := range g.Rev[to] {
		if r == from {
			return
		}
	}
	g.Rev[to] = append(g.Rev[to], from)
}

// Owner returns the nearest package directory that holds the file (testdata and embedded files belong to their package).
func (g *Graph) Owner(file string) (string, bool) {
	for dir := path.Dir(file); ; dir = path.Dir(dir) {
		if g.All[dir] {
			return dir, true
		}
		if dir == "." || dir == "/" {
			return "", false
		}
	}
}

// Affected returns the packages and every package that imports them, directly or not, sorted.
func (g *Graph) Affected(pkgs []string) []string {
	seen := map[string]bool{}
	queue := append([]string(nil), pkgs...)
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if seen[p] {
			continue
		}
		seen[p] = true
		queue = append(queue, g.Rev[p]...)
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func run(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...) //nolint:gosec // G204: the callers pass go and git with fixed verbs; only refs from the event are arguments
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
