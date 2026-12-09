package devtool

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// Exit codes of dq: 1 is a failed check or step, 2 a usage error, 3 an open item (the command needs something that does not exist yet).
const (
	ExitFail  = 1
	ExitUsage = 2
	ExitOpen  = 3
)

// ErrOpen marks a step that cannot run because a dependency is not built yet. The message names it.
var ErrOpen = errors.New("open item")

// Env is everything a command touches outside the process. Zero values mean the real thing; tests replace the fields.
type Env struct {
	Root     string // repository root; empty means the working directory
	Stdout   io.Writer
	Stderr   io.Writer
	Getenv   func(string) string
	Run      Runner
	Client   *http.Client
	LookPath func(string) (string, error) // nil means exec.LookPath
	Clock    clock.Clock
	Migrate  MigrateFunc                        // cmd/dq passes migrate.CLI.Run; nil is an open item
	DSNHosts func(dsn string) ([]string, error) // every host a DSN can connect to, fallbacks included (cmd/dq passes a pgconn parser); nil refuses --dsn
	Seed     SeedFunc                           // nil is an open item (seed generators are F00-U27/U28)
	Explain  ExplainFunc                        // nil is an open item (needs a database backed authz engine)
}

func (e Env) withDefaults() Env {
	if e.Root == "" {
		e.Root = "."
	}
	if e.Stdout == nil {
		e.Stdout = io.Discard
	}
	if e.Stderr == nil {
		e.Stderr = io.Discard
	}
	if e.Getenv == nil {
		e.Getenv = os.Getenv
	}
	if e.Run == nil {
		e.Run = ExecRun
	}
	if e.LookPath == nil {
		e.LookPath = exec.LookPath
	}
	if e.Client == nil {
		e.Client = &http.Client{}
	}
	if e.Clock == nil {
		e.Clock = clock.System()
	}
	return e
}

const usage = `usage: dq <command> [flags]
  dev [--profile tiny|small|large] [--no-seed] [--reset] [--stub] [--timeout 60s]
  up [--down]
  migrate up|down|status|repair|new|partitions ...
  gen [--check] [--catalogs dir]
  contract merge [--check] [--dir dir] [--out-dir dir]
  seed --profile tiny|small|large|xl [--seed N] [--workspace slug]
  lint [--base ref]
  explain-authz --user ID --atom ATOM --scope SCOPE`

// Main runs one dq command and returns the process exit code.
func Main(ctx context.Context, env Env, args []string) int {
	env = env.withDefaults()
	if len(args) == 0 {
		_, _ = fmt.Fprintln(env.Stderr, usage)
		return ExitUsage
	}
	var err error
	switch args[0] {
	case "gen":
		err = env.gen(ctx, args[1:])
	case "contract":
		err = env.contract(ctx, args[1:])
	case "lint":
		err = env.lint(ctx, args[1:])
	case "migrate":
		if isHelp(args[1:]) {
			_, _ = fmt.Fprintln(env.Stdout, usage)
			return 0
		}
		err = env.migrate(ctx, args[1:])
	case "seed":
		err = env.seed(ctx, args[1:])
	case "explain-authz":
		err = env.explain(ctx, args[1:])
	case "dev":
		err = env.dev(ctx, args[1:])
	case "up":
		err = env.up(ctx, args[1:])
	case "help", "-h", "--help":
		_, _ = fmt.Fprintln(env.Stdout, usage)
		return 0
	default:
		_, _ = fmt.Fprintf(env.Stderr, "dq: unknown command %q\n%s\n", args[0], usage)
		return ExitUsage
	}
	return env.exit(args[0], err)
}

func (e Env) exit(cmd string, err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.Is(err, ErrUsage):
		_, _ = fmt.Fprintf(e.Stderr, "dq %s: %v\n", cmd, err)
		return ExitUsage
	case errors.Is(err, ErrOpen):
		_, _ = fmt.Fprintf(e.Stderr, "dq %s: %v\n", cmd, err)
		return ExitOpen
	}
	_, _ = fmt.Fprintf(e.Stderr, "dq %s: %v\n", cmd, err)
	return ExitFail
}

// ErrUsage marks a usage error (exit 2); cmd/dq maps the migration runner's usage errors to it.
var ErrUsage = errors.New("usage")

func (e Env) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parse reads the flags of one command. -h and --help print the usage and the flag defaults to stdout and succeed.
func (e Env) parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, _ = fmt.Fprintf(e.Stdout, "usage: dq %s [flags]\n", fs.Name())
			fs.SetOutput(e.Stdout)
			fs.PrintDefaults()
			return err
		}
		return fmt.Errorf("%w: %s", ErrUsage, strings.TrimSpace(err.Error()))
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("%w: unexpected argument %q", ErrUsage, fs.Arg(0))
	}
	return nil
}

func isHelp(a []string) bool {
	return slices.Equal(a, []string{"-h"}) || slices.Equal(a, []string{"--help"})
}
