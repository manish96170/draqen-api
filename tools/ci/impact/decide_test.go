package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDecideForcesFull(t *testing.T) {
	cases := []struct{ name, event, labels, base, why string }{
		{"push", "push", "", "x", "event `push`"},
		{"merge group", "merge_group", "", "x", "event `merge_group`"},
		{"dispatch", "workflow_dispatch", "", "", "event `workflow_dispatch`"},
		{"schedule", "schedule", "", "", "event `schedule`"},
		{"label", "pull_request", "bug, ci:full", "x", "label `ci:full`"},
		{"no base", "pull_request", "", "", "no base commit"},
		{"bad base is an error, so full", "pull_request", "", "deadbeef", "running everything"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, _ := decide(c.event, t.TempDir(), c.base, "HEAD", c.labels)
			if !d.Full || !strings.Contains(d.Reasons[0], c.why) {
				t.Fatalf("want full because %q, got %+v", c.why, d)
			}
		})
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commit(t *testing.T, dir, msg string, files map[string]string) string {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", msg)
	return git(t, dir, "rev-parse", "HEAD")
}

func TestChangedFilesAndToken(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	base := commit(t, dir, "base", map[string]string{"a.txt": "1", "docs/old.md": "x"})
	git(t, dir, "rm", "-q", "docs/old.md")
	head := commit(t, dir, "work [CI Full]", map[string]string{"dir with space/b.go": "package b", "a.txt": "2"})
	files, err := ChangedFiles(dir, base, head)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a.txt", "dir with space/b.go", "docs/old.md"}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("got %q want %q", files, want)
	}
	msgs, err := commitMessages(dir, base, head)
	if err != nil || !HasFullToken(msgs) {
		t.Fatalf("token in %q (%v)", msgs, err)
	}
	if d, _ := decide("pull_request", dir, base, head, ""); !d.Full || !strings.Contains(d.Reasons[0], "[ci full]") {
		t.Fatalf("token must force full: %+v", d)
	}
	if HasFullToken("ci: full speed ahead") {
		t.Fatal("token needs the brackets")
	}
}

func TestGraphAffectedAndOwner(t *testing.T) {
	g := testGraph()
	got := g.Affected([]string{"internal/platform/db"})
	want := []string{"cmd/internal/boot", "cmd/server", "internal/issues", "internal/issues/api", "internal/platform/db", "tests/roles"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if o, ok := g.Owner("internal/issues/testdata/x/y.sql"); !ok || o != "internal/issues" {
		t.Fatalf("owner %q %v", o, ok)
	}
	if _, ok := g.Owner("nothing/here.txt"); ok {
		t.Fatal("no owner expected")
	}
	g.AddEdge("internal/issues", "internal/platform/db")
	g.AddEdge("internal/platform/db", "internal/issues") // a cycle must terminate
	if len(g.Affected([]string{"internal/issues"})) == 0 {
		t.Fatal("cycle")
	}
}

func TestOutputsAndMarkdown(t *testing.T) {
	d := Classify([]string{"docs/ADR.md"}, testGraph())
	txt := outputText(d)
	for _, k := range []string{"full=false", "run_unit=false", "run_dbtest=false", "run_contract=false", "run_lint=true", "run_security=true", "unit_packages=\n"} {
		if !strings.Contains(txt, k) {
			t.Errorf("outputs lack %q:\n%s", k, txt)
		}
	}
	md := d.Markdown(ModeShadow, Effective(d, ModeShadow), "pull_request", []string{"docs/ADR.md"})
	for _, k := range []string{"selective run", "| unit | SKIPPED |", "| lint | run |", "`docs/ADR.md`",
		"Would skip: unit, dbtest, contract, lockorder-full", "Effective plan: shadow: running everything"} {
		if !strings.Contains(md, k) {
			t.Errorf("markdown lacks %q:\n%s", k, md)
		}
	}
	if !strings.Contains(FullDecision("x").Markdown(ModeSelect, FullDecision("x"), "push", nil), "FULL run") {
		t.Error("full markdown")
	}
}

func allTrue(t *testing.T, d Decision) {
	t.Helper()
	txt := outputText(d)
	for _, k := range []string{"full=true", "run_unit=true", "run_dbtest=true", "run_contract=true", "run_lint=true", "run_security=true", "run_lockorder=true", "unit_packages=./...\n"} {
		if !strings.Contains(txt, k) {
			t.Errorf("effective outputs lack %q:\n%s", k, txt)
		}
	}
}

func TestModes(t *testing.T) {
	docs := Classify([]string{"docs/ADR.md"}, testGraph())
	for _, mode := range []string{ModeShadow, ModeFull, "", "Select", "bogus"} {
		t.Run("everything runs in mode "+mode, func(t *testing.T) { allTrue(t, Effective(docs, mode)) })
	}
	if got := Effective(docs, ModeSelect); !reflect.DeepEqual(got, docs) || got.Unit || got.Full {
		t.Fatalf("select must enforce the computed plan: %+v", got)
	}
	if r := Effective(docs, "bogus").Reasons[0]; !strings.Contains(r, "unknown mode `bogus`") {
		t.Fatal(r)
	}
}

func TestPlanJSONKeepsTheComputedPlan(t *testing.T) {
	docs := Classify([]string{"docs/ADR.md"}, testGraph())
	js := docs.PlanJSON([]string{"docs/ADR.md"})
	for _, k := range []string{`"run_unit":false`, `"run_dbtest":false`, `"full":false`, `"files":["docs/ADR.md"]`} {
		if !strings.Contains(js, k) {
			t.Errorf("plan lacks %s: %s", k, js)
		}
	}
	if strings.Contains(js, "\n") {
		t.Fatal("one line only")
	}
}
