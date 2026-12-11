// Command impact decides which CI suites a pull request has to run (see .github/workflows/README.md, "Test selection").
//
// Usage: impact -mode shadow|select|full -event pull_request -base <sha> -head <sha> [-labels a,b] [-output $GITHUB_OUTPUT] [-summary $GITHUB_STEP_SUMMARY]
//
// The computed decision is always reported; only -mode select enforces it, shadow (default), full and unknown modes make every
// output true. Every event but pull_request computes a full run. On a pull request the changed files and the Go packages they affect (the
// package and everything that imports it, under every build tag set) pick the suites. Any file no rule covers, any error,
// the label ci:full and the commit message token [ci full] run everything. The command never fails the job: an error
// is reported and answered with a full run. Exit code 2 only when the outputs cannot be written.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	event := flag.String("event", "pull_request", "github.event_name")
	base := flag.String("base", "", "base commit")
	head := flag.String("head", "HEAD", "head commit")
	labels := flag.String("labels", "", "comma separated pull request labels")
	root := flag.String("root", ".", "repository root")
	output := flag.String("output", "", "file to append key=value outputs to ($GITHUB_OUTPUT)")
	mode := flag.String("mode", ModeShadow, "shadow (compute, report, run everything), select (enforce) or full; anything else runs everything")
	plan := flag.String("plan", "", "file to write the computed plan to as JSON (miss log artifact)")
	summary := flag.String("summary", "", "file to append the markdown report to ($GITHUB_STEP_SUMMARY)")
	flag.Parse()

	d, files := decide(*event, *root, *base, *head, *labels)
	eff := Effective(d, *mode)
	for _, kv := range eff.Outputs() {
		fmt.Printf("%s=%s\n", kv[0], kv[1])
	}
	md := d.Markdown(*mode, eff, *event, files)
	extra := "mode=" + *mode + "\ncomputed=" + d.PlanJSON(files) + "\n"
	if err := appendTo(*plan, d.PlanJSON(files)); err != nil {
		fmt.Fprintln(os.Stderr, "impact:", err)
		os.Exit(2)
	}
	if err := appendTo(*output, outputText(eff)+extra); err != nil {
		fmt.Fprintln(os.Stderr, "impact:", err)
		os.Exit(2)
	}
	if err := appendTo(*summary, md); err != nil {
		fmt.Fprintln(os.Stderr, "impact:", err)
		os.Exit(2)
	}
}

func decide(event, root, base, head, labels string) (Decision, []string) {
	if event != "pull_request" {
		return FullDecision("event `" + event + "` always runs everything"), nil
	}
	for _, l := range strings.Split(labels, ",") {
		if strings.TrimSpace(l) == "ci:full" {
			return FullDecision("label `ci:full`"), nil
		}
	}
	if base == "" {
		return FullDecision("no base commit given: running everything"), nil
	}
	if msgs, err := commitMessages(root, base, head); err != nil {
		return FullDecision("cannot read commit messages (" + err.Error() + "): running everything"), nil
	} else if HasFullToken(msgs) {
		return FullDecision("commit message token `[ci full]`"), nil
	}
	files, err := ChangedFiles(root, base, head)
	if err != nil {
		return FullDecision("cannot list changed files (" + err.Error() + "): running everything"), nil
	}
	g, err := LoadGraph(root)
	if err != nil {
		return FullDecision("cannot build the package graph (" + err.Error() + "): running everything"), files
	}
	return Classify(files, g), files
}

func outputText(d Decision) string {
	var b strings.Builder
	for _, kv := range d.Outputs() {
		b.WriteString(kv[0] + "=" + kv[1] + "\n")
	}
	return b.String()
}

func appendTo(file, text string) error {
	if file == "" {
		return nil
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644) //nolint:gosec // G304: $GITHUB_OUTPUT and $GITHUB_STEP_SUMMARY paths of the runner
	if err != nil {
		return err
	}
	if _, err = f.WriteString(text + "\n"); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
