package devtool

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(wd, "..", "..", "..")
}

// binRunner builds each tools/gen command once and runs the binary for `go run ./tools/gen/<name> args`, so the drift loop does not link
// the generators again for every call.
type binRunner struct{ bins map[string]string }

func newBinRunner(t *testing.T, root string) binRunner {
	t.Helper()
	b := binRunner{bins: map[string]string{}}
	for _, g := range generators() {
		out := filepath.Join(t.TempDir(), g.name)
		cmd := exec.Command("go", "build", "-o", out, "./tools/gen/"+g.name) //nolint:gosec // fixed names from generators()
		cmd.Dir = root
		if msg, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", g.name, err, msg)
		}
		b.bins[g.name] = out
	}
	return b
}

func (b binRunner) Run(ctx context.Context, c Cmd) error {
	name := strings.TrimPrefix(c.Args[1], "./tools/gen/")
	cmd := exec.CommandContext(ctx, b.bins[name], c.Args[2:]...) //nolint:gosec // binary built by this test
	cmd.Dir, cmd.Stdout, cmd.Stderr = c.Dir, c.Stdout, c.Stderr
	return cmd.Run()
}

// The real generators, in a scratch output directory: current files pass, a corrupted or a missing file fails `dq gen --check` and names
// the generator. The committed internal/gen is never touched.
func TestGenCheckFailsOnDrift(t *testing.T) {
	root := repoRoot(t)
	dir := t.TempDir()
	runner := newBinRunner(t, root)
	run := func() (int, string) {
		errb := &syncBuf{}
		env := Env{Root: root, Stdout: &syncBuf{}, Stderr: errb, Run: runner.Run}
		return Main(context.Background(), env, []string{"gen", "--check", "--out-dir", dir}), errb.String()
	}
	env := Env{Root: root, Stdout: &syncBuf{}, Stderr: &syncBuf{}, Run: runner.Run}
	if c := Main(context.Background(), env, []string{"gen", "--out-dir", dir}); c != 0 {
		t.Fatalf("generate into scratch: %d", c)
	}
	if c, msg := run(); c != 0 {
		t.Fatalf("current output must pass: %d %s", c, msg)
	}
	for _, f := range []struct{ file, gen string }{{"routes_gen.go", "routes"}, {"events_gen.go", "eventcat"}, {"atoms_gen.go", "permcat"}, {"registries_gen.go", "registries"}} {
		p := filepath.Join(dir, f.file)
		orig, err := os.ReadFile(p) //nolint:gosec // scratch dir of this test
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, append(orig, []byte("// drift\n")...), 0o600); err != nil {
			t.Fatal(err)
		}
		if c, msg := run(); c != ExitFail || !strings.Contains(msg, f.gen) {
			t.Errorf("drifted %s: exit %d %q", f.file, c, msg)
		}
		if f.gen == "routes" { // a missing file is also drift
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if c, msg := run(); c != ExitFail || !strings.Contains(msg, f.gen) {
				t.Errorf("missing %s: exit %d %q", f.file, c, msg)
			}
		}
		if err := os.WriteFile(p, orig, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// The committed generated files are current (what the CI contract job runs).
func TestCommittedGeneratedFilesAreCurrent(t *testing.T) {
	errb := &syncBuf{}
	root := repoRoot(t)
	env := Env{Root: root, Stdout: &syncBuf{}, Stderr: errb, Run: newBinRunner(t, root).Run}
	if c := Main(context.Background(), env, []string{"gen", "--check"}); c != 0 {
		t.Fatalf("exit %d: %s", c, errb.String())
	}
}
