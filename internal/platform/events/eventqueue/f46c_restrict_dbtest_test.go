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

// R3-2: an omitted USING or WITH CHECK is TRUE in PostgreSQL. A restrictive policy recreated without an expression restores a forged context's access and
// must fail the contract; a FOR ALL policy with only USING is checked by that USING (accepted on consumer_inbox only when pinned).
func TestOmittedPolicyExpressionsAreNotAPin(t *testing.T) {
	const inboxDrop, outboxDrop = `DROP POLICY system_nil_only ON consumer_inbox; `, `DROP POLICY system_insert_nil_only ON outbox; `
	const in, out = `CREATE POLICY system_nil_only ON consumer_inbox AS RESTRICTIVE `, `CREATE POLICY system_insert_nil_only ON outbox AS RESTRICTIVE `
	const to = ` TO draqen_system`
	type probe func(*pgx.Conn, uuid.UUID) bool // true: a forged context reaches tenant data
	inboxHole := func(c *pgx.Conn, ws uuid.UUID) bool {
		var n int
		return c.QueryRow(context.Background(), `SELECT count(*) FROM consumer_inbox WHERE workspace_id = $1`, ws).Scan(&n) == nil && n > 0
	}
	outboxHole := func(c *pgx.Conn, ws uuid.UUID) bool {
		_, err := c.Exec(context.Background(), `INSERT INTO outbox (id, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
		  VALUES (gen_random_uuid(), $1, 0, 'forged', 'x', gen_random_uuid(), 'k', '{}', '{}', gen_random_uuid()::text)`, ws)
		return err == nil
	}
	for _, c := range []struct {
		name, sql string
		hole      probe
		ok        bool
		silent    bool // shut out but refused anyway (f46d)
	}{
		{"inbox ALL without expressions", inboxDrop + in + `FOR ALL` + to, inboxHole, false, false},
		{"inbox ALL with only USING (true)", inboxDrop + in + `FOR ALL` + to + ` USING (true)`, inboxHole, false, false},
		{"inbox ALL with only WITH CHECK (true)", inboxDrop + in + `FOR ALL` + to + ` WITH CHECK (true)`, inboxHole, false, false},
		{"inbox ALL with only a pinned WITH CHECK", inboxDrop + in + `FOR ALL` + to + ` WITH CHECK (workspace_id IS NULL)`, inboxHole, false, false},
		{"inbox ALL with only a pinned USING", inboxDrop + in + `FOR ALL` + to + ` USING (workspace_id IS NULL)`, inboxHole, true, false},
		{"outbox INSERT without expression", outboxDrop + out + `FOR INSERT` + to, outboxHole, false, false},
		{"outbox INSERT WITH CHECK (true)", outboxDrop + out + `FOR INSERT` + to + ` WITH CHECK (true)`, outboxHole, false, false},
		{"outbox ALL without expressions", outboxDrop + out + `FOR ALL` + to, outboxHole, false, false},
		{"outbox ALL with only USING (true)", outboxDrop + out + `FOR ALL` + to + ` USING (true)`, outboxHole, false, false},
		{"outbox ALL with only WITH CHECK (true)", outboxDrop + out + `FOR ALL` + to + ` WITH CHECK (true)`, outboxHole, false, false},
		{"outbox ALL with only a pinned USING hides tenant rows from the relay", outboxDrop + out + `FOR ALL` + to + ` USING (workspace_id IS NULL)`, outboxHole, false, true},
	} {
		e := startPG(t)
		ws := uuid.New()
		if _, err := e.admin.Exec(context.Background(), `INSERT INTO consumer_inbox (consumer, event_id, workspace_id) VALUES ('c', gen_random_uuid(), $1)`, ws); err != nil {
			t.Fatal(err)
		}
		sys, err := pgx.Connect(context.Background(), e.sys)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sys.Exec(context.Background(), `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
			t.Fatal(err)
		}
		if c.hole(sys, ws) {
			t.Fatalf("%s: the intact database is open to a forged context", c.name)
		}
		if _, err := e.admin.Exec(context.Background(), c.sql); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := c.hole(sys, ws); got != (!c.ok && !c.silent) {
			t.Errorf("%s: forged-context access possible = %v", c.name, got)
		}
		if err := check(t, e); c.ok != (err == nil) {
			t.Errorf("%s: contract result %v, accepted should be %v", c.name, err, c.ok)
		}
		_ = sys.Close(context.Background())
	}
}
