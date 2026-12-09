//go:build dbtest

package roles

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// The verification hook runs exactly once per successful bootstrap, after the credentials are set, on the bootstrap connection; its failure is a
// coded error, and it never runs when an earlier step failed.
func TestRoleBootstrapRunsTheVerificationHookLast(t *testing.T) {
	b := newBootEnv(t)
	ctx := context.Background()
	calls, authedAtCall := 0, false
	p := b.params("boot")
	p.Verify = func(ctx context.Context, c *pgx.Conn) error {
		calls++
		authedAtCall = b.canLogin("draqen_app") == nil
		return nil
	}
	if err := migrate.Roles(ctx, p); err != nil || calls != 1 || !authedAtCall {
		t.Fatalf("calls=%d credentialsSetBeforeHook=%v err=%v", calls, authedAtCall, err)
	}
	p.Verify = func(context.Context, *pgx.Conn) error {
		calls++
		return errors.New("boom with " + b.secret["draqen_app"])
	}
	re := wantCode(t, migrate.Roles(ctx, p), "verify")
	if calls != 2 || errors.Unwrap(re) == nil {
		t.Fatalf("calls=%d", calls)
	}
	if strings.Contains(re.Error(), b.secret["draqen_app"]) {
		t.Fatal("the hook error text reached the RolesError text")
	}
	p.DSN = b.dsn("plain", "draqen")
	_ = migrate.Roles(ctx, p)
	if calls != 2 {
		t.Fatal("the hook ran after a refused principal")
	}
}
