package devtool

import (
	"context"
	"io"
	"os"
	"os/exec"
)

// Cmd is one child process. Env entries are added to the parent environment.
type Cmd struct {
	Dir    string
	Env    []string
	Name   string
	Args   []string
	Stdout io.Writer
	Stderr io.Writer
}

// Runner starts a child and waits for it. A non-zero exit is an error.
type Runner func(ctx context.Context, c Cmd) error

// ExecRun runs a real process.
func ExecRun(ctx context.Context, c Cmd) error {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...) //nolint:gosec // argv is built by this package, never by a shell
	cmd.Dir = c.Dir
	cmd.Env = append(os.Environ(), c.Env...)
	cmd.Stdout, cmd.Stderr = c.Stdout, c.Stderr
	return cmd.Run()
}

func (e Env) do(ctx context.Context, env []string, name string, args ...string) error {
	return e.Run(ctx, Cmd{Dir: e.Root, Env: env, Name: name, Args: args, Stdout: e.Stdout, Stderr: e.Stderr})
}
