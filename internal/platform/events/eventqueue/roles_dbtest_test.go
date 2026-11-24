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
		{"GRANT UPDATE (envelope) ON outbox TO draqen_system", "system role can UPDATE envelope"},
		{"REVOKE UPDATE (relayed_at) ON outbox FROM draqen_system", "lacks UPDATE on relayed_at"},
		{"REVOKE SELECT (ordering_key) ON outbox FROM draqen_system", "lacks SELECT on a metadata column"},
		{"DROP POLICY system_upd ON outbox", "no UPDATE policy of outbox"},
		{"DROP POLICY system_ins ON consumer_inbox", "no INSERT policy of consumer_inbox"},
		{"REVOKE EXECUTE ON FUNCTION ops.system_outbox_envelope(uuid, timestamptz) FROM draqen_system", "system_outbox_envelope"},
		{"GRANT draqen_app TO draqen_system", "member of draqen_app"},
		{"ALTER ROLE draqen_system BYPASSRLS", "BYPASSRLS"},
		{"REVOKE INSERT ON consumer_inbox FROM draqen_app", "draqen_app lacks INSERT on consumer_inbox"},
		{"REVOKE UPDATE (attempts) ON outbox FROM draqen_app", "draqen_app lacks UPDATE"},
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
	disp, _ := events.NewDispatcher(events.DispatcherConfig{DB: d, Consumers: func(string) []events.Consumer { return []events.Consumer{&probe{name: "c"}} }})
	ref := `{"v":1,"outbox_id":"` + uuid.NewString() + `","created_at":"2026-11-24T10:00:00Z","type":"issue.created"}`
	if err := disp.Deliver(context.Background(), "events-rules", ws, events.DispatchKind, []byte(ref)); !errors.Is(err, events.ErrRoleContract) {
		t.Fatalf("Deliver: %v", err)
	}
	if p.n() != 0 || scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NOT NULL") != 0 || scalar[int](t, e.admin, "SELECT count(*) FROM consumer_inbox") != 0 {
		t.Fatal("a refused relay or dispatcher did work")
	}
}

// Refusal as the real role, and the relay's own statements: the system role cannot read an envelope or touch a tenant row's mark, and no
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
	if tag, err := c.Exec(ctx, "UPDATE outbox SET relayed_at = now() WHERE workspace_id IS NOT NULL"); err != nil || tag.RowsAffected() != 0 {
		t.Fatalf("system role marked a tenant row: %v %v", tag, err)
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
