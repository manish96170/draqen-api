package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Decision is the set of suites a change has to run.
type Decision struct {
	Unit, DBTest, Contract, Lint, Security, Lockorder, Full bool
	UnitPackages                                            []string // go test arguments of the unit job; ["./..."] when Full
	Reasons                                                 []string // one line per rule that fired
}

// FullDecision runs everything. The reason is the first line of the report.
func FullDecision(reason string) Decision {
	return Decision{Unit: true, DBTest: true, Contract: true, Lint: true, Security: true, Lockorder: true, Full: true,
		UnitPackages: []string{"./..."}, Reasons: []string{reason}}
}

// Outputs are the key/value pairs written to $GITHUB_OUTPUT.
func (d Decision) Outputs() [][2]string {
	b := func(v bool) string { return fmt.Sprint(v) }
	return [][2]string{
		{"full", b(d.Full)}, {"run_unit", b(d.Unit)}, {"run_dbtest", b(d.DBTest)}, {"run_contract", b(d.Contract)},
		{"run_lint", b(d.Lint)}, {"run_security", b(d.Security)}, {"run_lockorder", b(d.Lockorder)},
		{"unit_packages", strings.Join(d.UnitPackages, " ")},
	}
}

// Suites lists the suite names with their state, in a fixed order, for the report.
func (d Decision) Suites() []string {
	names := []struct {
		n string
		v bool
	}{{"unit", d.Unit}, {"dbtest", d.DBTest}, {"contract", d.Contract}, {"lint", d.Lint}, {"security", d.Security}, {"lockorder-full", d.Lockorder}}
	var out []string
	for _, s := range names {
		state := "SKIPPED"
		if s.v {
			state = "run"
		}
		out = append(out, s.n+": "+state)
	}
	return out
}

// Mode says whether the computed decision is enforced.
const (
	ModeShadow = "shadow" // compute and report, run everything (default)
	ModeSelect = "select" // enforce the computed decision
	ModeFull   = "full"   // run everything (rollback)
)

// Effective returns the decision the jobs obey in the given mode: only select enforces the computed one, every other
// value (shadow, full, anything unknown) runs everything.
func Effective(computed Decision, mode string) Decision {
	switch mode {
	case ModeSelect:
		return computed
	case ModeShadow:
		return FullDecision("shadow: running everything, the computed plan is only reported")
	case ModeFull:
		return FullDecision("full: running everything (mode full)")
	}
	return FullDecision("unknown mode `" + mode + "`: running everything")
}

// WouldSkip lists the suites the computed decision skips.
func (d Decision) WouldSkip() []string {
	var out []string
	for _, s := range d.Suites() {
		if n, st, _ := strings.Cut(s, ": "); st == "SKIPPED" {
			out = append(out, n)
		}
	}
	return out
}

// PlanJSON is the computed plan on one line, for the job output and the miss-log artifact.
func (d Decision) PlanJSON(files []string) string {
	b, _ := json.Marshal(map[string]any{
		"full": d.Full, "run_unit": d.Unit, "run_dbtest": d.DBTest, "run_contract": d.Contract, "run_lint": d.Lint,
		"run_security": d.Security, "run_lockorder": d.Lockorder, "unit_packages": d.UnitPackages, "reasons": d.Reasons, "files": files,
	})
	return string(b)
}

// Markdown renders the job summary: the computed plan, what it would skip, and the plan the jobs really follow.
func (d Decision) Markdown(mode string, eff Decision, event string, files []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### Test selection (event `%s`, mode `%s`)\n\n", event, mode)
	if d.Full {
		b.WriteString("**Computed plan: FULL run**: every suite runs.\n\n")
	} else {
		b.WriteString("**Computed plan: selective run**.\n\n")
	}
	b.WriteString("| Suite | Computed |\n|---|---|\n")
	for _, s := range d.Suites() {
		n, st, _ := strings.Cut(s, ": ")
		fmt.Fprintf(&b, "| %s | %s |\n", n, st)
	}
	if skip := d.WouldSkip(); len(skip) > 0 {
		fmt.Fprintf(&b, "\n**Would skip: %s**\n", strings.Join(skip, ", "))
	} else {
		b.WriteString("\nWould skip: nothing\n")
	}
	if !d.Full {
		fmt.Fprintf(&b, "\nUnit packages: `%s`\n", strings.Join(d.UnitPackages, " "))
	}
	b.WriteString("\nWhy:\n\n")
	for _, r := range d.Reasons {
		b.WriteString("- " + r + "\n")
	}
	if eff.Full && !d.Full {
		fmt.Fprintf(&b, "\n**Effective plan: %s**\n", eff.Reasons[0])
	} else if eff.Full {
		b.WriteString("\n**Effective plan: everything runs.**\n")
	} else {
		b.WriteString("\n**Effective plan: the computed plan is enforced** (mode select). Skipped suites report success as required checks.\n")
	}
	fmt.Fprintf(&b, "\nChanged files: %d", len(files))
	if len(files) > 0 {
		sorted := append([]string(nil), files...)
		sort.Strings(sorted)
		if len(sorted) > 40 {
			sorted = append(sorted[:40], "...")
		}
		b.WriteString("\n\n<details><summary>files</summary>\n\n```\n" + strings.Join(sorted, "\n") + "\n```\n</details>")
	}
	b.WriteString("\n\nForce a full run: label `ci:full`, or `[ci full]` in a commit message. Mode comes from the repo variable CI_IMPACT_MODE (shadow, select, full).\n")
	return b.String()
}
