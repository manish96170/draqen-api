//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

func (b *bootEnv) up(rp migrate.RolesParams) ([]migrate.Record, error) {
	return migrate.Up(context.Background(), migrate.UpParams{DSN: b.dsn("draqen_migrate", "draqen"), Dir: root + "/db/migrations", Release: "0.0.1",
		LockWait: 30 * time.Second, Roles: &rp})
}

// The bootstrap runs before the migrations on the same entrypoint: a refused bootstrap applies nothing; a good one lets the migrations (which refuse a
// cluster without the roles) pass, and the process-start audit accepts the result.
func TestUpRunsTheRoleBootstrapFirst(t *testing.T) {
	b := newBootEnv(t)
	ctx := context.Background()
	bad := b.params("boot")
	bad.DSN = b.dsn("draqen_migrate", "draqen") // not a CREATEROLE principal
	if _, err := b.up(bad); err == nil {
		t.Fatal("a refused bootstrap must stop the run")
	} else {
		_ = wantCode(t, err, "principal")
	}
	var reg *string
	if err := b.conn(t, "postgres", "draqen").QueryRow(ctx, `SELECT to_regclass('platform.schema_migrations')::text`).Scan(&reg); err != nil || reg != nil {
		t.Fatalf("migrations ran after a refused bootstrap: %v %v", reg, err)
	}
	if _, err := b.conn(t, "postgres", "draqen").Exec(ctx, `ALTER DATABASE draqen SET draqen.migration_roles = 'boot'`); err != nil {
		t.Fatal(err)
	}
	good := b.params("boot")
	good.Verify = func(ctx context.Context, c *pgx.Conn) error { return db.AssertRoles(ctx, c) }
	recs, err := b.up(good)
	if err != nil || len(recs) == 0 {
		t.Fatalf("%v %v", recs, err)
	}
	app, err := pgx.Connect(ctx, fmt.Sprintf("postgres://draqen_app:%s@%s/draqen?sslmode=disable", b.secret["draqen_app"], b.addr))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Close(ctx) }()
	if err := db.AssertRoleGraph(ctx, connQuerier{app}); err != nil {
		t.Errorf("the process-start audit: %v", err)
	}
}
