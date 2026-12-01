//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// expectMigrationFailure applies the migrations and requires ops.check_roles to refuse with the given text; a failed run leaves no
// half-applied roles migration (each file is one transaction).
func (e *env) expectMigrationFailure(t testing.TB, contains string) {
	t.Helper()
	ctx := context.Background()
	conn, err := migrate.Dial(ctx, e.dsn("draqen_migrate", "draqen"), 2*time.Minute, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	r, err := migrate.New(migrate.NewPgStore(conn, nil), e.migFS(), migrate.Options{Release: "0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Up(ctx); err == nil || !strings.Contains(err.Error(), contains) {
		t.Fatalf("want a refusal mentioning %q, got %v", contains, err)
	}
}
