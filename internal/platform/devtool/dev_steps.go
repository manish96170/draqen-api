package devtool

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func (e Env) devInfra(ctx context.Context, reset bool) error {
	if reset {
		if err := e.compose(ctx, e.project(), nil, "down", "-v"); err != nil {
			return fmt.Errorf("reset: %w", err)
		}
		_ = os.RemoveAll(filepath.Join(e.Root, "tmp", "dq-seeded"))
	}
	if err := e.compose(ctx, e.project(), nil, "up", "-d"); err != nil {
		return fmt.Errorf("compose up: %w", err)
	}
	if err := e.compose(ctx, e.project(), nil, "up", "-d", "--wait", "postgres", "mailpit"); err != nil {
		return fmt.Errorf("waiting for postgres: %w", err)
	}
	return nil
}

// devSeed seeds once per profile (marker file under tmp/, which is ignored by git). A missing seeder is reported and skipped.
func (e Env) devSeed(ctx context.Context, profile string) {
	marker := filepath.Join(e.Root, "tmp", "dq-seeded", profile)
	if _, err := os.Stat(marker); err == nil {
		return
	}
	err := e.seed(ctx, []string{"--profile", profile})
	if errors.Is(err, ErrOpen) {
		_, _ = fmt.Fprintf(e.Stderr, "dq dev: seed skipped: %v\n", err)
		return
	}
	if err != nil {
		_, _ = fmt.Fprintf(e.Stderr, "dq dev: seed failed: %v\n", err)
		return
	}
	if os.MkdirAll(filepath.Dir(marker), 0o750) == nil {
		_ = os.WriteFile(marker, nil, 0o600)
	}
}

// devServer starts the server (or the stub). The returned channel yields the process result; stop ends it.
func (e Env) devServer(ctx context.Context, get func(string) string, stub bool, onExit func()) (<-chan error, func(), error) {
	sctx, cancel := context.WithCancel(ctx)
	if stub {
		_, _ = fmt.Fprintln(e.Stderr, "dq dev: --stub: GET /v1/health is served by the dev stub, not by cmd/server")
		done, err := e.serveStub(sctx, e.serverAddr())
		if err != nil {
			cancel()
			return nil, nil, err
		}
		return done, cancel, nil
	}
	name, args := "go", []string{"run", "-tags", "eventcat", "./cmd/server"}
	if p, err := e.LookPath("air"); err == nil {
		name, args = p, []string{"-c", "deploy/compose/.air.toml"}
	}
	env := append(envPairs(get, "DB_APP_DSN", "QUEUE_MODE", "STAGE", "MIGRATE_ON_BOOT"), "HTTP_ADDR="+e.serverAddr())
	done := make(chan error, 1)
	go func() {
		done <- e.Run(sctx, Cmd{Dir: e.Root, Env: env, Unset: dsnKeys(), NoDB: true, Name: name, Args: args, Stdout: e.Stdout, Stderr: e.Stderr})
		onExit()
	}()
	return done, cancel, nil
}
