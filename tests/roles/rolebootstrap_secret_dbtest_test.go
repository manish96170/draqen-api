//go:build dbtest

package roles

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

func TestRoleBootstrapSecretsNeverReachLogsErrorsOrTheServer(t *testing.T) {
	b := newBootEnv(t)
	ctx := context.Background()
	su := b.conn(t, "postgres", "postgres")
	for _, q := range []string{`ALTER SYSTEM SET log_statement = 'all'`, `ALTER SYSTEM SET log_min_error_statement = 'debug5'`, `SELECT pg_reload_conf()`} {
		if _, err := su.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(time.Second)
	var errs []string
	collect := func(err error) {
		if err != nil {
			errs = append(errs, err.Error(), migrate.Reason(err))
		}
	}
	collect(migrate.Roles(ctx, b.params("boot")))
	p := b.params("boot")
	p.Resolve = func(context.Context, string) (string, error) {
		return "", errors.New("lookup of " + b.secret["draqen_app"] + " failed")
	}
	collect(migrate.Roles(ctx, p))
	short := b.params("boot")
	short.Refs = map[string]string{"draqen_app": "env:DRAQEN_SHORT"}
	short.Resolve = func(context.Context, string) (string, error) { return "tooshort", nil }
	collect(migrate.Roles(ctx, short))
	_ = wantCode(t, migrate.Roles(ctx, short), "password")
	if len(errs) != 4 {
		t.Fatalf("expected 2 failures with both texts, got %v", errs)
	}
	logs, err := exec.Command("sh", "-c", `docker logs $(docker ps -q --filter publish=`+b.addr[strings.LastIndex(b.addr, ":")+1:]+`) 2>&1`).CombinedOutput()
	if err != nil || !strings.Contains(string(logs), "ALTER ROLE") {
		t.Fatalf("the server log does not show the statements (the check would prove nothing): %v", err)
	}
	for _, s := range b.secret {
		for _, e := range errs {
			if strings.Contains(e, s) {
				t.Errorf("a secret reached an error text: %q", e)
			}
		}
		if strings.Contains(string(logs), s) {
			t.Error("a plaintext secret reached the server log")
		}
	}
}
