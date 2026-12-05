package devtool

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// up starts Floci (compose profile floci), builds the arm64 zips and deploys the dev-local CDK stack (F00 8.13). --down stops Floci and
// removes its volume. The dev-local stack is F27: while deploy/cdk has no app, up starts and checks Floci, then reports the deploy as an
// open item (exit 3) instead of claiming a smoke pass.
func (e Env) up(ctx context.Context, args []string) error {
	fs := e.flags("up")
	down := fs.Bool("down", false, "stop Floci (its own project, never the dq dev stack)")
	volumes := fs.Bool("volumes", false, "with --down: also remove the Floci volume")
	timeout := fs.Duration("timeout", 2*time.Minute, "how long to wait for Floci")
	if err := e.parse(fs, args); err != nil {
		return err
	}
	if err := e.guardStage("up"); err != nil {
		return err
	}
	if err := e.validateEnv(); err != nil {
		return err
	}
	if *down {
		a := []string{"down"}
		if *volumes {
			if !strings.HasPrefix(e.flociProject(), "dq-floci-") {
				return fmt.Errorf("--volumes refused: project %q is not a dq-floci- project", e.flociProject())
			}
			a = append(a, "-v")
		}
		return e.compose(ctx, e.flociProject(), []string{"floci"}, a...)
	}
	if err := e.compose(ctx, e.flociProject(), []string{"floci"}, "up", "-d", "floci"); err != nil {
		return fmt.Errorf("compose up: %w", err)
	}
	hctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	if err := e.waitHTTP(hctx, "http://127.0.0.1:"+e.pick("FLOCI_PORT", "4566")+"/", true); err != nil {
		return fmt.Errorf("floci: %w", err)
	}
	if err := e.do(ctx, nil, "make", "build-arm64"); err != nil {
		return fmt.Errorf("build zips: %w", err)
	}
	if _, err := os.Stat(filepath.Join(e.Root, "deploy", "cdk", "package.json")); err != nil {
		return fmt.Errorf("%w: Floci is running and the zips are built, but deploy/cdk has no app to deploy the dev-local stack (F27); smoke not run", ErrOpen)
	}
	env := []string{"AWS_ENDPOINT_URL=http://127.0.0.1:" + e.pick("FLOCI_PORT", "4566"), "AWS_ACCESS_KEY_ID=test", "AWS_SECRET_ACCESS_KEY=test", "AWS_REGION=us-east-1"}
	cdk := []string{"cdk", "deploy", "--require-approval", "never", "-c", "stage=dev-local"}
	if err := e.do(ctx, env, "npx", append([]string{"--prefix", "deploy/cdk"}, cdk...)...); err != nil {
		return fmt.Errorf("cdk deploy dev-local: %w", err)
	}
	return nil
}
