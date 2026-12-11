package main

import (
	"fmt"
	"sort"
	"strings"
)

// classifier folds the effect of every changed file into one Decision. Any file no rule covers sets full.
type classifier struct {
	g        *Graph
	d        Decision
	owners   map[string]bool
	extra    map[string]bool
	reasons  map[string]bool
	fullWhy  []string
	dbtest   bool
	contract bool
	unitOnly bool // some rule asked for the unit job
}

// Classify maps the changed paths (deleted ones included) to the suites to run. Lint and security always run.
func Classify(files []string, g *Graph) Decision {
	c := &classifier{g: g, owners: map[string]bool{}, extra: map[string]bool{}, reasons: map[string]bool{}}
	if len(files) == 0 {
		return FullDecision("no changed files found: running everything")
	}
	for _, f := range files {
		c.file(f)
	}
	return c.result()
}

func (c *classifier) why(format string, a ...any) { c.reasons[fmt.Sprintf(format, a...)] = true }

func (c *classifier) full(f, why string) {
	c.fullWhy = append(c.fullWhy, fmt.Sprintf("`%s`: %s => FULL", f, why))
}

func (c *classifier) pkgs(f, what string, patterns ...string) {
	c.unitOnly = true
	for _, p := range patterns {
		c.extra[p] = true
	}
	c.why("`%s`: %s => unit %s", f, what, strings.Join(patterns, " "))
}

func (c *classifier) goPkg(f string) {
	dir, ok := c.g.Owner(f)
	if !ok {
		c.full(f, "no rule and no Go package owns this path (new top-level path? add a rule in tools/ci/impact)")
		return
	}
	c.owners[dir] = true
	c.why("`%s`: Go package `%s` and its dependents", f, dir)
}

func (c *classifier) result() Decision {
	if len(c.fullWhy) > 0 {
		sort.Strings(c.fullWhy)
		d := FullDecision(c.fullWhy[0])
		d.Reasons = c.fullWhy
		return d
	}
	d := c.d
	d.Lint, d.Security = true, true
	var roots []string
	for p := range c.owners {
		roots = append(roots, p)
	}
	affected := c.g.Affected(roots)
	unit := map[string]bool{}
	contract := false
	for p := range c.extra {
		unit[p] = true
	}
	for _, p := range affected {
		if c.g.Default[p] {
			unit[toArg(p)] = true
		}
		if underAny(p, "internal", "tests", "tools/lint") {
			d.DBTest = true
		}
		if underAny(p, "contract", "tools/contract", "tools/gen", "cmd/dq") {
			contract = true // the contract job builds cmd/dq and merges the fragments
		}
		if underAny(p, "internal", "tools/lint", "tests/lockorder") {
			d.Lockorder = true
		}
	}
	d.DBTest = d.DBTest || c.dbtest
	d.Contract = c.contract || contract
	d.Unit = len(unit) > 0 || c.unitOnly
	if d.Unit {
		unit["./tools/..."] = true // repo-wide guards (lints, agentdocs, generators) are cheap and read files from everywhere
		d.UnitPackages = keys(unit)
	}
	d.Reasons = keys(c.reasons)
	if len(d.Reasons) == 0 {
		d.Reasons = []string{"nothing but lint and security applies"}
	}
	return d
}

func toArg(p string) string {
	if p == "." {
		return "./"
	}
	return "./" + p
}

func underAny(p string, prefixes ...string) bool {
	for _, pre := range prefixes {
		if p == pre || strings.HasPrefix(p, pre+"/") {
			return true
		}
	}
	return false
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
