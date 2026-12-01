//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// R2-2: the PUBLIC ws_isolation policy is keyed on a setting the system role can set itself, so the nil-only limits of draqen_system on consumer_inbox and
// outbox INSERT live in RESTRICTIVE policies. The contract must refuse a database that lost one, and the loss must be a real exposure (proved here).
func TestLostRestrictivePolicyIsRefusedAndWasExploitable(t *testing.T) {
	forged := func(t *testing.T, e env) (*pgx.Conn, uuid.UUID) {
		ws := uuid.New()
		seed(t, e.admin, ws, 1, 1, "events-rules")
		if _, err := e.admin.Exec(context.Background(), `INSERT INTO consumer_inbox (consumer, event_id, workspace_id) VALUES ('c', gen_random_uuid(), $1)`, ws); err != nil {
			t.Fatal(err)
		}
		c, err := pgx.Connect(context.Background(), e.sys)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close(context.Background()) })
		if _, err := c.Exec(context.Background(), `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
			t.Fatal(err)
		}
		return c, ws
	}
	inbox := func(c *pgx.Conn, ws uuid.UUID) error {
		var n int
		if err := c.QueryRow(context.Background(), `SELECT count(*) FROM consumer_inbox WHERE workspace_id = $1`, ws).Scan(&n); err != nil || n != 0 {
			return errors.Join(errors.New("tenant inbox rows reachable"), err)
		}
		return nil
	}
	outbox := func(c *pgx.Conn, ws uuid.UUID) error {
		_, err := c.Exec(context.Background(), `INSERT INTO outbox (id, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
		  VALUES (gen_random_uuid(), $1, 0, 'forged', 'x', gen_random_uuid(), 'k', '{}', '{}', gen_random_uuid()::text)`, ws)
		return err
	}
	for _, c := range []struct {
		name, drop string
		closed     func(*pgx.Conn, uuid.UUID) bool
	}{
		{"consumer_inbox restrictive policy", `DROP POLICY system_nil_only ON consumer_inbox`, func(c *pgx.Conn, ws uuid.UUID) bool { return inbox(c, ws) == nil }},
		{"outbox insert restrictive policy", `DROP POLICY system_insert_nil_only ON outbox`, func(c *pgx.Conn, ws uuid.UUID) bool { return outbox(c, ws) != nil }},
	} {
		e := startPG(t)
		sys, ws := forged(t, e)
		if !c.closed(sys, ws) {
			t.Fatalf("%s: the intact database is not closed to a forged context", c.name)
		}
		if err := check(t, e); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if _, err := e.admin.Exec(context.Background(), c.drop); err != nil {
			t.Fatal(err)
		}
		if c.closed(sys, ws) {
			t.Errorf("%s: dropping it did not open the hole, the test proves nothing", c.name)
		}
		if err := check(t, e); !errors.Is(err, events.ErrRoleContract) {
			t.Errorf("%s: the contract accepted the lost policy: %v", c.name, err)
		}
	}
}

func TestContractRefusesWidenedInboxAndOutboxPolicies(t *testing.T) {
	for name, sql := range map[string]string{
		"definer inbox policy":       `CREATE POLICY wide ON consumer_inbox FOR ALL TO draqen_definer USING (true) WITH CHECK (true)`,
		"public inbox policy":        `CREATE POLICY wide ON consumer_inbox FOR ALL TO PUBLIC USING (true) WITH CHECK (true)`,
		"public outbox policy":       `CREATE POLICY wide ON outbox FOR ALL TO PUBLIC USING (true) WITH CHECK (true)`,
		"restrictive pin widened":    `ALTER POLICY system_nil_only ON consumer_inbox USING (true) WITH CHECK (true)`,
		"restrictive insert widened": `ALTER POLICY system_insert_nil_only ON outbox WITH CHECK (true)`,
	} {
		e := startPG(t)
		if _, err := e.admin.Exec(context.Background(), sql); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := check(t, e); !errors.Is(err, events.ErrRoleContract) {
			t.Errorf("%s: contract accepted it: %v", name, err)
		}
	}
}
