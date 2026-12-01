//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestClaimConsumerInboxIsScopedAndIdempotent(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	app, su := e.conn(t, "draqen_app", "draqen"), e.conn(t, "postgres", "draqen")
	ev := uuid.New()
	inTenantTx(t, app, wsA, "", func(tx pgx.Tx) {
		claim := func(c string, id any) (bool, error) {
			var first bool
			err := tx.QueryRow(ctx, `SELECT ops.claim_consumer_inbox($1, $2)`, c, id).Scan(&first)
			return first, err
		}
		if f, err := claim("c1", ev); err != nil || !f {
			t.Fatalf("first claim: %v %v", f, err)
		}
		if f, err := claim("c1", ev); err != nil || f {
			t.Fatalf("a redelivery must not be first: %v %v", f, err)
		}
		if f, err := claim("c2", ev); err != nil || !f {
			t.Fatalf("another consumer has its own claim: %v %v", f, err)
		}
		for name, a := range map[string][]any{"empty consumer": {"", ev}, "null consumer": {nil, ev}, "null event": {"c", nil}, "long consumer": {strings.Repeat("c", 201), ev}} {
			sp, _ := tx.Begin(ctx)
			if _, err := sp.Exec(ctx, `SELECT ops.claim_consumer_inbox($1, $2)`, a...); sqlState(err) != "22023" {
				t.Errorf("%s: %v", name, err)
			}
			_ = sp.Rollback(ctx)
		}
	})
	var n int
	if err := su.QueryRow(ctx, `SELECT count(*) FROM consumer_inbox`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a rolled back transaction left %d claims", n)
	}
	tx, err := app.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var first bool
	if _, err := tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, wsA); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT ops.claim_consumer_inbox('c1', $1)`, ev).Scan(&first); err != nil || !first {
		t.Fatal(first, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := su.QueryRow(ctx, `SELECT count(*) FROM consumer_inbox WHERE consumer = 'c1' AND event_id = $1 AND workspace_id = $2`, ev, wsA).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the claim carries the context workspace: %d %v", n, err)
	}
	inTenantTx(t, app, wsA, "", func(tx pgx.Tx) {
		if err := tx.QueryRow(ctx, `SELECT ops.claim_consumer_inbox('c1', $1)`, ev).Scan(&first); err != nil || first {
			t.Errorf("a committed claim is seen by the next transaction: %v %v", first, err)
		}
	})
}

func TestClaimConsumerInboxRefusals(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	app, ev := e.conn(t, "draqen_app", "draqen"), uuid.New()
	inTenantTx(t, app, uuid.Nil, "", func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `SELECT ops.claim_consumer_inbox('c1', $1)`, ev); sqlState(err) != "42501" {
			t.Errorf("a claim without a workspace context must be refused: %v", err)
		}
	})
	inTenantTx(t, app, wsA, pgx.RepeatableRead, func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `SELECT ops.claim_consumer_inbox('c9', $1)`, ev); sqlState(err) != "25000" {
			t.Errorf("a claim below READ COMMITTED must be refused (25000): %v", err)
		}
	})
	for _, u := range []string{"draqen_system", "draqen_worker", "draqen_authn", "draqen_public", "draqen_reporting"} {
		if _, err := e.conn(t, u, "draqen").Exec(ctx, `SELECT ops.claim_consumer_inbox('c', $1)`, ev); sqlState(err) != "42501" {
			t.Errorf("%s executes ops.claim_consumer_inbox: %v", u, err)
		}
	}
}

// A hostile search_path with a temp table of the same name changes nothing: the function body is schema-qualified and pinned.
func TestClaimConsumerInboxIgnoresAHostileSearchPath(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	app := e.conn(t, "draqen_app", "draqen")
	tx, err := app.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, q := range []string{`SELECT app.set_context('` + wsA.String() + `', NULL, 'internal', 'user')`, `CREATE TEMP TABLE consumer_inbox (consumer text, event_id uuid, workspace_id uuid)`, `SET LOCAL search_path = pg_temp, public`} {
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	var first bool
	if err := tx.QueryRow(ctx, `SELECT ops.claim_consumer_inbox('c', $1)`, uuid.New()).Scan(&first); err != nil || !first {
		t.Fatal(first, err)
	}
	var shadow int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM pg_temp.consumer_inbox`).Scan(&shadow); err != nil || shadow != 0 {
		t.Fatalf("the shadow table was written: %d %v", shadow, err)
	}
}
