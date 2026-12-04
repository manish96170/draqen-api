package main

import (
	"errors"
	"fmt"
	"go/ast"
	"os"
	"runtime/debug"
	"strings"
)

func inScope(rel string) bool {
	if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.Contains(rel, "testdata/") {
		return false
	}
	if strings.HasPrefix(rel, "internal/platform/testkit/") || strings.HasPrefix(rel, "internal/testkit/") {
		return false
	}
	return strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/")
}

// unan is something the lint could not analyse: a package that does not type-check, a file no configuration compiles, a call chain it
// stopped following. Each one is a finding unless a reviewed entry of the allow file acknowledges it with a reason.
type unan struct{ Kind, Name, Why string }

type result struct {
	Findings                                        []finding
	Acknowledged                                    []unan
	Packages, Files, Functions, Configs, Unanalysed int
}

// run returns every finding, the unanalysed items that are not acknowledged included.
func run(root string) ([]finding, error) {
	r, err := analyse(root)
	return r.Findings, err
}

func analyse(root string) (res result, err error) {
	defer func() {
		if r := recover(); r != nil {
			if os.Getenv("LINT_TRACE") != "" {
				fmt.Fprintln(os.Stderr, string(debug.Stack()))
			}
			res, err = result{}, fmt.Errorf("internal error, refusing to pass: %v", r)
		}
	}()
	src, err := readSources(root)
	if err != nil {
		return res, err
	}
	cfgs, err := src.configs()
	if err != nil {
		return res, err
	}
	var out []finding
	var un []unan
	var fails []string
	seen, pkgs, covered := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, c := range cfgs {
		rels, err := src.selected(c)
		if err != nil {
			return res, err
		}
		key := c.goos + "|" + strings.Join(rels, ",")
		if seen[key] {
			continue
		}
		seen[key] = true
		res.Configs++
		tw, errs, err := src.world(rels, c.goos)
		if msg, ok := configFailure(err, c); ok {
			fails = append(fails, msg)
			continue
		}
		if err != nil {
			return res, withFailures(fails, err)
		}
		for _, r := range rels {
			covered[r] = true
		}
		for _, p := range tw.Pkgs {
			pkgs[p.Path] = true
		}
		f, u, n := analyseWorld(tw, errs, src.root, c.name())
		out, un, res.Functions = append(out, f...), append(un, u...), res.Functions+n
	}
	if len(fails) > 0 {
		return res, errors.New(strings.Join(fails, "\n"))
	}
	un = append(un, uncovered(src.rels, covered)...)
	res.Packages, res.Files = len(pkgs), len(covered)
	out, res.Acknowledged, res.Unanalysed, err = acknowledge(src.root, out, un)
	res.Findings = dedupe(sortFindings(out))
	return res, err
}

// root walks one declaration or literal from a clean state, as an entry point nothing else calls.
func (k *walker) root(fr *frame, n ast.Node) {
	s := &st{}
	k.rec = nil
	switch x := n.(type) {
	case *ast.BlockStmt:
		k.block(fr, s, x.List)
		if !s.dead {
			k.exit(fr, s, false)
		}
	case *ast.GenDecl:
		k.genDecl(fr, s, x)
	}
}

func dedupe(in []finding) []finding {
	var out []finding
	for i, f := range in {
		if i == 0 || f != in[i-1] {
			out = append(out, f)
		}
	}
	return out
}

// configFailure labels the type-check failure of one build configuration, so analyse can go on to the next one.
func configFailure(err error, c config) (string, bool) {
	var tc *typeCheckError
	if !errors.As(err, &tc) {
		return "", false
	}
	return "[" + c.name() + "] " + tc.Error(), true
}

func uncovered(rels []string, covered map[string]bool) (un []unan) {
	for _, rel := range rels {
		if !covered[rel] {
			un = append(un, unan{"file", rel, "no build configuration compiles it"})
		}
	}
	return un
}

// withFailures keeps the type errors already collected from earlier configurations next to a later fatal failure.
func withFailures(fails []string, err error) error {
	if len(fails) == 0 {
		return err
	}
	return errors.New(strings.Join(fails, "\n") + "\n" + err.Error())
}
