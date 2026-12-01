//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// inTenantTx runs fn in a transaction of c under the context of ws (app.set_context) and always rolls back unless keep.
func inTenantTx(t testing.TB, c *pgx.Conn, ws uuid.UUID, iso pgx.TxIsoLevel, fn func(tx pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	tx, err := c.BeginTx(ctx, pgx.TxOptions{IsoLevel: iso})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if ws != uuid.Nil {
		if _, err := tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, ws); err != nil {
			t.Fatal(err)
		}
	}
	fn(tx)
}

func relayRow(t testing.TB, e *env, ws any, topics string) (id string, at time.Time) {
	t.Helper()
	if err := e.conn(t, "postgres", "draqen").QueryRow(context.Background(), `INSERT INTO outbox (id, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
	  VALUES (gen_random_uuid(), $1, 0, 'x.y', 'x', gen_random_uuid(), 'k', $2::text[], '{"marker":"secret"}', gen_random_uuid()::text) RETURNING id::text, created_at`, ws, topics).Scan(&id, &at); err != nil {
		t.Fatal(err)
	}
	return id, at
}

// D4: draqen_app has no direct access to outbox (beyond INSERT) or to consumer_inbox: envelope reads and inbox claims go through definer functions.
func TestAppHasNoDirectOutboxOrInboxAccess(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	inTenantTx(t, e.conn(t, "draqen_app", "draqen"), wsA, "", func(tx pgx.Tx) {
		for _, q := range []string{`SELECT id FROM outbox`, `SELECT envelope FROM outbox`, `SELECT * FROM outbox`, `SELECT count(*) FROM outbox_default`, `UPDATE outbox SET relayed_at = now()`, `DELETE FROM outbox`,
			`SELECT * FROM consumer_inbox`, `SELECT count(*) FROM consumer_inbox`, `INSERT INTO consumer_inbox (consumer, event_id, workspace_id) VALUES ('c', gen_random_uuid(), '` + wsA.String() + `')`,
			`UPDATE consumer_inbox SET consumer = 'x'`, `DELETE FROM consumer_inbox`} {
			sp, _ := tx.Begin(ctx)
			if _, err := sp.Exec(ctx, q); sqlState(err) != "42501" {
				t.Errorf("app ran %q: %v", q, err)
			}
			_ = sp.Rollback(ctx)
		}
	})
}

func TestReadOutboxEnvelopeNeedsTheContextWorkspace(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	aID, aAt := relayRow(t, e, wsA, "{events-rules}")
	bID, bAt := relayRow(t, e, wsB, "{events-rules}")
	nID, nAt := relayRow(t, e, nil, "{events-config}")
	const q = `SELECT envelope::text, topics FROM ops.read_outbox_envelope($1::uuid, $2)`
	app := e.conn(t, "draqen_app", "draqen")
	inTenantTx(t, app, wsA, "", func(tx pgx.Tx) {
		var env string
		var topics []string
		if err := tx.QueryRow(ctx, q, aID, aAt).Scan(&env, &topics); err != nil || !strings.Contains(env, "secret") || len(topics) != 1 || topics[0] != "events-rules" {
			t.Fatalf("own envelope: %q %v %v", env, topics, err)
		}
		for name, a := range map[string][]any{"another workspace's row": {bID, bAt}, "an instance row": {nID, nAt}, "a wrong timestamp": {aID, aAt.Add(time.Microsecond)}, "an unknown id": {uuid.New().String(), aAt}} {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM (`+q+`) s`, a...).Scan(&n); err != nil || n != 0 {
				t.Errorf("%s answered: %d %v", name, n, err)
			}
		}
	})
	inTenantTx(t, app, uuid.Nil, "", func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, q, aID, aAt); sqlState(err) != "42501" {
			t.Errorf("a call without a workspace context must be refused: %v", err)
		}
	})
	for _, u := range []string{"draqen_system", "draqen_worker", "draqen_authn", "draqen_public", "draqen_reporting"} {
		if _, err := e.conn(t, u, "draqen").Exec(ctx, q, aID, aAt); sqlState(err) != "42501" {
			t.Errorf("%s executes ops.read_outbox_envelope: %v", u, err)
		}
	}
}

// The system role marks relay state (UPDATE of the three mark columns) across workspaces and nothing else of the table.
func TestSystemMarksRelayColumnsOnly(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	sys := e.conn(t, "draqen_system", "draqen")
	for _, g := range gucStates {
		resetGUC(t, sys)
		if _, err := sys.Exec(ctx, g.sql); err != nil {
			t.Fatal(err)
		}
		for _, ws := range []uuid.UUID{wsA, wsB} {
			tag, err := sys.Exec(ctx, `UPDATE outbox SET relayed_at = NULL, attempts = 1, next_attempt_at = now() WHERE workspace_id = $1`, ws)
			if err != nil || tag.RowsAffected() != 1 {
				t.Errorf("GUC %s: marking %s: %v %v", g.name, ws, tag, err)
			}
		}
		for _, q := range []string{`UPDATE outbox SET envelope = '{}'`, `UPDATE outbox SET workspace_id = NULL`, `UPDATE outbox SET type = 'z'`, `UPDATE outbox SET topics = '{}'`, `DELETE FROM outbox`, `TRUNCATE outbox`,
			`INSERT INTO outbox (id, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key) VALUES (gen_random_uuid(), '` + wsA.String() + `', 0, 'x', 'x', gen_random_uuid(), 'k', '{}', '{}', 'f')`} {
			if _, err := sys.Exec(ctx, q); sqlState(err) != "42501" {
				t.Errorf("GUC %s: system ran %q: %v", g.name, q, err)
			}
		}
	}
}
