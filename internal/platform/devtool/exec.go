package devtool

import (
	"context"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// Cmd is one child process. Env entries are added to the parent environment.
type Cmd struct {
	Dir    string
	Env    []string
	Unset  []string // variables removed from the inherited environment
	NoDB   bool     // also remove every inherited DB_*DSN* and DB_*_FILE variable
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
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(c.Unset, k) && (!c.NoDB || !isDBSecretVar(k)) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, c.Env...)
	cmd.Stdout, cmd.Stderr = c.Stdout, c.Stderr
	return cmd.Run()
}

func (e Env) do(ctx context.Context, env []string, name string, args ...string) error {
	return e.Run(ctx, Cmd{Dir: e.Root, Env: env, Name: name, Args: args, Stdout: e.Stdout, Stderr: e.Stderr})
}

// isDBSecretVar is a database connection setting: DB_..DSN.. (also _SSM, _SECRET_ARN) or a DB_.._FILE (a DSN read from a file).
func isDBSecretVar(k string) bool {
	return strings.HasPrefix(k, "DB_") && (strings.Contains(k, "DSN") || strings.HasSuffix(k, "_FILE"))
}
