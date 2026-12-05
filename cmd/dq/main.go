// Command dq: developer CLI (F00 8.13, F28 8.8). The commands live in internal/platform/devtool; this file wires the ones that need a
// database driver (migrate) so devtool itself imports none.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/manish96170/draqen-api/internal/platform/devtool"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	env := devtool.Env{Stdout: os.Stdout, Stderr: os.Stderr, Migrate: runMigrate, DSNHosts: dsnHosts}
	code := devtool.Main(ctx, env, os.Args[1:])
	stop()
	os.Exit(code)
}
