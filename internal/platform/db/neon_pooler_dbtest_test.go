//go:build dbtest

package db

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func scalar(t *testing.T, c *pgx.Conn, q string) string {
	t.Helper()
	var s string
	if err := c.QueryRow(context.Background(), q).Scan(&s); err != nil {
		t.Fatalf("query failed: sqlstate %q", sqlState(err))
	}
	return s
}

// The hazard neonlint guards: a session-level SET survives into the next client of the shared server connection, SET LOCAL does not.
func TestPoolerSessionSetLeaksLocalDoesNot(t *testing.T) {
	_, dsn := startPG(t)
	bdsn := startBouncer(t, dsn)
	ctx := context.Background()
	a, err := pgx.Connect(ctx, bdsn)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close(ctx)
	b, err := pgx.Connect(ctx, bdsn)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close(ctx)
	if _, err := a.Exec(ctx, "SET app.leak = 'session'"); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, b, "SELECT coalesce(current_setting('app.leak', true), '')"); got != "session" {
		t.Fatalf("expected the session SET to leak through transaction pooling (that is why neonlint bans it), got %q", got)
	}
	tx, _ := a.Begin(ctx)
	if _, err := tx.Exec(ctx, "SET LOCAL app.local = 'x'"); err != nil {
		t.Fatal(err)
	}
	_ = tx.Commit(ctx)
	if got := scalar(t, b, "SELECT coalesce(current_setting('app.local', true), '')"); got != "" {
		t.Fatalf("SET LOCAL leaked: %q", got)
	}
}

// Two DB handles (two client pools) alternate on one server connection: tenant context never crosses, in the product's exec mode.
func TestPoolerTenantContextNeverCrosses(t *testing.T) {
	admin, dsn := startPG(t)
	bdsn := startBouncer(t, dsn)
	wsA, wsB, user := uuid.New(), uuid.New(), uuid.New()
	for i, ws := range []uuid.UUID{wsA, wsB} {
		for _, q := range []string{"INSERT INTO ws VALUES ($1, 1)", "INSERT INTO members VALUES ($1, '" + user.String() + "', 1)"} {
			if _, err := admin.Exec(context.Background(), q, ws); err != nil {
				t.Fatal(err)
			}
		}
		for j := 0; j <= i; j++ {
			if _, err := admin.Exec(context.Background(), "INSERT INTO items VALUES ($1, $2)", ws, j); err != nil {
				t.Fatal(err)
			}
		}
	}
	var wg sync.WaitGroup
	errs := make(chan string, 4)
	for ws, want := range map[uuid.UUID]int{wsA: 1, wsB: 2} {
		d := openPG(t, bdsn, pgx.QueryExecModeCacheDescribe)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				err := d.WithTx(actorCtx(ws, user), TxOptions{}, func(c context.Context, tx Tx) error {
					var n int
					if err := tx.QueryRow(c, "SELECT count(*) FROM items").Scan(&n); err != nil {
						return err
					}
					if n != want {
						return fmt.Errorf("saw %d rows, want %d", n, want)
					}
					return nil
				})
				if err != nil {
					errs <- fmt.Sprintf("sqlstate %q: %v", sqlState(err), strings.Contains(err.Error(), "saw"))
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

// The deploy/sql/neon_roles.sql fixture is the role shape AssertRoles accepts; each Neon-specific privilege error is refused.
func TestNeonRolesFixture(t *testing.T) {
	admin, _ := startPG(t)
	ctx := context.Background()
	fx, err := os.ReadFile("../../../deploy/sql/neon_roles.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "DROP OWNED BY draqen_app; DROP ROLE draqen_app"); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, string(fx)); err != nil {
		t.Fatalf("fixture: sqlstate %q", sqlState(err))
	}
	if err := AssertRoles(ctx, admin); err != nil {
		t.Fatalf("fixture must pass: %v", err)
	}
	for _, c := range []struct{ bad, undo string }{
		{"ALTER ROLE draqen_app BYPASSRLS", "ALTER ROLE draqen_app NOBYPASSRLS"},
		{"GRANT neon_superuser TO draqen_app", "REVOKE neon_superuser FROM draqen_app"},
		{"ALTER ROLE draqen_system BYPASSRLS", "ALTER ROLE draqen_system NOBYPASSRLS"},
		{"ALTER ROLE draqen_app SUPERUSER", "ALTER ROLE draqen_app NOSUPERUSER"},
	} {
		if _, err := admin.Exec(ctx, c.bad); err != nil {
			t.Fatal(err)
		}
		if err := AssertRoles(ctx, admin); err == nil || !strings.Contains(err.Error(), ErrRoleViolation.Error()) {
			t.Errorf("%s: not refused: %v", c.bad, err)
		}
		if _, err := admin.Exec(ctx, c.undo); err != nil {
			t.Fatal(err)
		}
	}
	if err := AssertRoles(ctx, admin); err != nil {
		t.Fatalf("after undo: %v", err)
	}
}
