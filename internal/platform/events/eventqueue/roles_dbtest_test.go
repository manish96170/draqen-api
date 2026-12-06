//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

func check(t *testing.T, e env) error {
	t.Helper()
	c, err := pgx.Connect(context.Background(), e.sys)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	return events.CheckRoleContract(context.Background(), c)
}

// Each grant of RelayContract is read from the catalogue: undoing it, or widening the system role, is reported and the relay and the dispatcher
// refuse to start (nothing is published, nothing is claimed).
func TestRoleContractMutations(t *testing.T) {
	if err := check(t, startPG(t)); err != nil {
		t.Fatalf("the stand-in grants must satisfy the contract: %v", err)
	}
	for _, c := range []struct{ sql, want string }{
		{"GRANT SELECT (envelope) ON outbox TO draqen_system", "system role can SELECT envelope"},
		{"GRANT SELECT (payload_ref) ON outbox TO draqen_system", "system role can SELECT envelope"},
		{"GRANT UPDATE (envelope) ON outbox TO draqen_system", "system role can UPDATE a column of outbox other than"},
		{"REVOKE UPDATE (relayed_at) ON outbox FROM draqen_system", "lacks UPDATE on relayed_at"},
		{"REVOKE SELECT (ordering_key) ON outbox FROM draqen_system", "lacks SELECT on a metadata column"},
		{"DROP POLICY system_relay_write ON outbox", "no UPDATE policy of outbox"},
		{"DROP POLICY system_inbox_insert ON consumer_inbox", "no INSERT policy of consumer_inbox"},
		{"REVOKE EXECUTE ON FUNCTION ops.system_outbox_envelope(uuid, timestamptz) FROM draqen_system", "system_outbox_envelope"},
		{"GRANT draqen_app TO draqen_system", "member of draqen_app"},
		{"ALTER ROLE draqen_system BYPASSRLS", "BYPASSRLS"},
		{"GRANT SELECT ON consumer_inbox TO draqen_app", "draqen_app has a privilege on consumer_inbox"},
		{"GRANT INSERT (consumer) ON consumer_inbox TO draqen_app", "draqen_app has a privilege on consumer_inbox"},
		{"GRANT SELECT ON outbox_relay_state TO draqen_app", "draqen_app has a privilege on outbox_relay_state"},
		{"GRANT UPDATE (leader_id) ON outbox_relay_state TO draqen_app", "draqen_app has a privilege on outbox_relay_state"},
		{"GRANT SELECT (id) ON outbox TO draqen_app", "draqen_app has a SELECT, UPDATE or REFERENCES privilege on outbox"},
		{"GRANT UPDATE (attempts) ON outbox TO draqen_app", "draqen_app has a SELECT, UPDATE or REFERENCES privilege on outbox"},
		{"GRANT UPDATE (workspace_id) ON outbox TO draqen_system", "system role can UPDATE a column of outbox other than"},
		{"ALTER TABLE outbox_default NO FORCE ROW LEVEL SECURITY", "a partition of outbox lacks FORCE"},
		{"CREATE POLICY p ON consumer_inbox_default USING (true)", "a partition of consumer_inbox lacks FORCE"},
		{"REVOKE EXECUTE ON FUNCTION ops.read_outbox_envelope(uuid, timestamptz) FROM draqen_app", "ops.read_outbox_envelope"},
		{"GRANT EXECUTE ON FUNCTION ops.read_outbox_envelope(uuid, timestamptz) TO PUBLIC", "ops.read_outbox_envelope"},
		{"GRANT EXECUTE ON FUNCTION ops.claim_consumer_inbox(text, uuid) TO draqen_system", "ops.claim_consumer_inbox"},
		{"ALTER FUNCTION ops.claim_consumer_inbox(text, uuid) RESET search_path", "ops.claim_consumer_inbox"},
		{"ALTER FUNCTION ops.claim_consumer_inbox(text, uuid) OWNER TO draqen_app", "ops.claim_consumer_inbox"},
		{"ALTER FUNCTION ops.read_outbox_envelope(uuid, timestamptz) OWNER TO draqen_migrate", "ops.read_outbox_envelope"},
		{"GRANT EXECUTE ON FUNCTION ops.claim_consumer_inbox(text, uuid) TO draqen_worker", "ops.claim_consumer_inbox"},
		{"GRANT EXECUTE ON FUNCTION ops.system_outbox_envelope(uuid, timestamptz) TO draqen_worker", "ops.system_outbox_envelope"},
		{`CREATE OR REPLACE FUNCTION ops.read_outbox_envelope(p_id uuid, p_at timestamptz) RETURNS TABLE (envelope jsonb, topics text[]) LANGUAGE sql STABLE SECURITY DEFINER
		  SET search_path = pg_catalog, pg_temp AS $f$ SELECT o.envelope, o.topics FROM public.outbox o WHERE o.id = p_id AND o.created_at = p_at $f$`, "ops.read_outbox_envelope"},
		{`CREATE OR REPLACE FUNCTION ops.claim_consumer_inbox(p_consumer text, p_event uuid) RETURNS boolean LANGUAGE sql VOLATILE SECURITY DEFINER
		  SET search_path = pg_catalog, pg_temp AS $f$ SELECT true $f$`, "ops.claim_consumer_inbox"},
		{"ALTER POLICY definer_tenant_envelope ON outbox USING (true)", "policy definer_tenant_envelope of outbox"},
		{"DROP POLICY definer_tenant_envelope ON outbox", "policy definer_tenant_envelope of outbox"},
		{"ALTER TABLE outbox NO FORCE ROW LEVEL SECURITY", "outbox does not ENABLE and FORCE"},
		{"REVOKE INSERT ON jobs FROM draqen_system", "system role lacks INSERT on jobs"},
	} {
		e := startPG(t)
		if _, err := e.admin.Exec(context.Background(), c.sql); err != nil {
			t.Fatalf("%s: %v", c.sql, err)
		}
		err := check(t, e)
		// roles are shared by the whole cluster: undo role-level mutations at once
		_, _ = e.admin.Exec(context.Background(), "ALTER ROLE draqen_system NOBYPASSRLS; REVOKE draqen_app FROM draqen_system")
		if !errors.Is(err, events.ErrRoleContract) || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: got %v, want %q", c.sql, err, c.want)
		}
	}
}

func TestBroadSystemRoleStopsRelayAndDispatcher(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 2, "events-rules")
	if _, err := e.admin.Exec(context.Background(), "GRANT SELECT (envelope) ON outbox TO draqen_system"); err != nil {
		t.Fatal(err)
	}
	p, d := &recPub{}, e.open(t)
	r := newRelayDB(t, d, p, nil)
	if _, err := r.Sweep(context.Background(), 0); !errors.Is(err, events.ErrRoleContract) {
		t.Fatalf("Sweep: %v", err)
	}
	if err := r.Run(context.Background()); !errors.Is(err, events.ErrRoleContract) {
		t.Fatalf("Run: %v", err)
	}
	disp, _ := events.NewDispatcher(events.DispatcherConfig{DB: d, Registry: sealed(t, &probe{name: "c"})})
	ref := `{"v":1,"outbox_id":"` + uuid.NewString() + `","created_at":"2026-11-24T10:00:00Z","type":"issue.created"}`
	if err := disp.Deliver(context.Background(), "events-rules", ws, events.DispatchKind, []byte(ref)); !errors.Is(err, events.ErrRoleContract) {
		t.Fatalf("Deliver: %v", err)
	}
	if p.n() != 0 || scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NOT NULL") != 0 || scalar[int](t, e.admin, "SELECT count(*) FROM consumer_inbox") != 0 {
		t.Fatal("a refused relay or dispatcher did work")
	}
}

// Refusal as the real role, and the relay's own statements: the system role cannot read or change an envelope, and no
// statement the relay runs as the system role mentions the envelope.
func TestSystemRoleNeverReadsTenantEnvelope(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 2, "events-rules")
	ctx := context.Background()
	c, err := pgx.Connect(ctx, e.sys)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	var pe *pgconn.PgError
	if _, err := c.Exec(ctx, "SELECT envelope FROM outbox"); !errors.As(err, &pe) || pe.Code != "42501" {
		t.Fatalf("system role read an envelope: %v", err)
	}
	if tag, err := c.Exec(ctx, "UPDATE outbox SET attempts = attempts WHERE workspace_id IS NOT NULL"); err != nil || tag.RowsAffected() != 2 {
		t.Fatalf("the system role marks tenant rows (D4): %v %v", tag, err)
	}
	if _, err := c.Exec(ctx, "UPDATE outbox SET envelope = '{}'"); !errors.As(err, &pe) || pe.Code != "42501" {
		t.Fatalf("system role changed an envelope: %v", err)
	}
	f := newFault(e.open(t), "")
	if _, err := newRelayDB(t, f, &recPub{}, nil).Sweep(ctx, 0); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.log) == 0 {
		t.Fatal("no system statement was observed (the check would pass vacuously)")
	}
	for _, s := range f.log {
		if strings.Contains(s, "envelope") && !strings.Contains(s, "has_column_privilege") { // the catalogue check names the column to prove it is NOT readable
			t.Fatalf("the relay read an envelope as the system role: %s", s)
		}
	}
}
