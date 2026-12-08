// Command dq: developer CLI (F00 8.13, F28 8.8). The commands live in internal/platform/devtool. The public build links no database driver
// (F28-U19, B52-5): the hooks that need one (migrate, --dsn host parsing) are wired only by the ops build (go build -tags ops), see hooks_ops.go.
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
	env := devtool.Env{Stdout: os.Stdout, Stderr: os.Stderr, Migrate: dbMigrate, DSNHosts: dbDSNHosts}
	code := devtool.Main(ctx, env, os.Args[1:])
	stop()
	os.Exit(code)
}
