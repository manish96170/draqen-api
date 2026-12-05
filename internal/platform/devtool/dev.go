package devtool

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// dev brings up the local stack (Postgres+pgvector, MinIO, Mailpit), migrates, seeds the first time, starts the server and waits for
// GET /v1/health (F00 section 8.13). The health wait is bounded by --timeout (60 s). The real server stops at start-up while ports are
// missing; then dq dev prints the server output (which lists them) and fails. --stub serves /v1/health from the dev stub instead.
func (e Env) dev(ctx context.Context, args []string) error {
	fs := e.flags("dev")
	profile := fs.String("profile", "tiny", "seed profile: tiny|small|large")
	noSeed := fs.Bool("no-seed", false, "skip seeding")
	reset := fs.Bool("reset", false, "remove the dev volumes first")
	stub := fs.Bool("stub", false, "serve /v1/health from the dev stub instead of cmd/server")
	timeout := fs.Duration("timeout", 60*time.Second, "how long to wait for /v1/health")
	dsnFlag := fs.String("dsn", "", "postgres:// DSN to use instead of the compose Postgres (loopback hosts only)")
	remote := fs.Bool("allow-remote", false, "allow a non-loopback --dsn host; needs STAGE=dev set explicitly")
	if err := e.parse(fs, args); err != nil {
		return err
	}
	dsn, err := e.devChecks(*dsnFlag, *remote)
	if err != nil {
		return err
	}
	start := e.Clock.Now()
	if err := e.devInfra(ctx, *reset); err != nil {
		return err
	}
	get := e.withDev(dsn)
	if err := e.Migrate.orOpen()(ctx, get, []string{"up"}); err != nil {
		return fmt.Errorf("migrate up: %w", err)
	}
	if !*noSeed {
		e.devSeed(ctx, *profile)
	}
	hctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	srvDone, stop, err := e.devServer(ctx, get, *stub, cancel)
	if err != nil {
		return err
	}
	defer stop()
	url := healthURL(e.serverAddr())
	if err := e.waitHealth(hctx, url); err != nil {
		select {
		case serr := <-srvDone:
			return fmt.Errorf("the server stopped before it answered (%v); its output is above. If it lists missing ports see WAVE1-BATCH11 open item 2, or run dq dev --stub", serr)
		default:
			return err
		}
	}
	_, _ = fmt.Fprintf(e.Stdout, "dq dev: %s is healthy after %s\n  api      %s\n  minio    http://localhost:%s (console)\n  mailpit  http://localhost:%s\n",
		url, e.Clock.Now().Sub(start).Round(time.Millisecond), strings.TrimSuffix(url, "/v1/health"), e.pick("MINIO_CONSOLE_PORT", "9001"), e.pick("MAILPIT_UI_PORT", "8025"))
	select {
	case <-ctx.Done():
		return nil
	case err := <-srvDone:
		if err != nil && !errors.Is(err, context.Canceled) {
			return fmt.Errorf("the server stopped: %w", err)
		}
		return nil
	}
}

// orOpen returns the function, or one that reports the open item.
func (m MigrateFunc) orOpen() MigrateFunc {
	if m != nil {
		return m
	}
	return func(context.Context, func(string) string, []string) error {
		return fmt.Errorf("%w: dq migrate is not wired into this binary", ErrOpen)
	}
}

// devChecks is everything dq dev verifies before it touches docker or a database: the stage, the environment values and the target DSN.
func (e Env) devChecks(dsnFlag string, remote bool) (string, error) {
	if err := e.guardStage("dev"); err != nil {
		return "", err
	}
	if err := e.validateEnv(); err != nil {
		return "", err
	}
	return e.devTarget(dsnFlag, remote)
}
