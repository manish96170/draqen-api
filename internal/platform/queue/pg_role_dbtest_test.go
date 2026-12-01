//go:build dbtest

package queue_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func connect(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

// The activation gate: with a system role broader than queue.RoleContract nothing starts, nothing is claimed, and the error says why.
func TestBroadSystemRoleIsRefusedEverywhere(t *testing.T) {
	admin, app, sys := startPG(t)
	ctx := context.Background()
	if _, err := admin.Exec(ctx, `GRANT SELECT ON jobs TO draqen_system`); err != nil {
		t.Fatal(err)
	}
	ws := uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO jobs (id, workspace_id, queue, kind, run_at) VALUES ($1, $2, 'jobs-bulk', 'test.noop', now() - interval '1 minute')`, uuid.New(), ws); err != nil {
		t.Fatal(err)
	}
	var called atomic.Int64
	h := func(context.Context, queue.Delivery) error { called.Add(1); return nil }
	q := queue.NewPostgresWith(openDB(t, app, sys), newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	sctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := q.Subscribe(sctx, "jobs-bulk", h, queue.SubOpts{}); !errors.Is(err, queue.ErrRoleContract) || !strings.Contains(err.Error(), "payload") {
		t.Fatalf("Subscribe: %v", err)
	}
	if _, err := q.Reap(ctx); !errors.Is(err, queue.ErrRoleContract) {
		t.Fatalf("Reap: %v", err)
	}
	if err := q.Publish(ctx, msg("jobs-bulk", "test.noop", ws, `{}`)); !errors.Is(err, queue.ErrRoleContract) {
		t.Fatalf("Publish: %v", err)
	}
	if called.Load() != 0 || count(t, admin, "state <> 'queued'") != 0 || count(t, admin, "true") != 1 {
		t.Fatal("a refused queue claimed, ran or wrote a job")
	}
	broad := queue.NewPostgresWith(openDB(t, app, sys), newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.TestModeBroadSystemRole(queue.PGConfig{ReapEvery: -1}))
	tctx, tcancel := context.WithTimeout(ctx, 3*time.Second)
	defer tcancel()
	go broad.Subscribe(tctx, "jobs-bulk", h, queue.SubOpts{})
	eventually(t, "test mode starts the broad role", func() bool { return called.Load() == 1 })
}

type mutation struct{ break_, fix, want string }

// Conformance: the checks U58's real roles migration must pass. Each deviation from the contract is caught by name.
func TestRoleContractConformanceAndMutations(t *testing.T) {
	admin, _, sys := startPG(t)
	ctx := context.Background()
	if err := queue.CheckRoleContract(ctx, connect(t, sys)); err != nil {
		t.Fatalf("the fixture must meet the contract: %v", err)
	}
	for _, m := range []mutation{
		{"GRANT SELECT (payload) ON jobs TO draqen_system", "REVOKE SELECT (payload) ON jobs FROM draqen_system", "can SELECT payload"},
		{"GRANT UPDATE (payload) ON jobs TO draqen_system", "REVOKE UPDATE (payload) ON jobs FROM draqen_system", "can UPDATE payload"},
		{"GRANT SELECT (result) ON jobs TO draqen_system", "REVOKE SELECT (result) ON jobs FROM draqen_system", "can SELECT payload or result"},
		{"REVOKE SELECT (kind) ON jobs FROM draqen_system", "GRANT SELECT (kind) ON jobs TO draqen_system", "lacks SELECT on a lifecycle column"},
		{"REVOKE SELECT (created_at) ON jobs FROM draqen_system", "GRANT SELECT (created_at) ON jobs TO draqen_system", "lacks SELECT on a lifecycle column"},
		{"REVOKE SELECT (dispatched_at) ON jobs FROM draqen_system", "GRANT SELECT (dispatched_at) ON jobs TO draqen_system", "lacks SELECT on a lifecycle column"},
		{"REVOKE UPDATE (state) ON jobs FROM draqen_system", "GRANT UPDATE (state) ON jobs TO draqen_system", "lacks UPDATE on a lifecycle column"},
		{"REVOKE UPDATE (dispatched_at) ON jobs FROM draqen_system", "GRANT UPDATE (dispatched_at) ON jobs TO draqen_system", "lacks UPDATE on a lifecycle column"},
		{"GRANT SELECT (last_error) ON jobs TO draqen_system", "REVOKE SELECT (last_error) ON jobs FROM draqen_system", "outside its read list"},
		{"GRANT UPDATE (workspace_id) ON jobs TO draqen_system", "REVOKE UPDATE (workspace_id) ON jobs FROM draqen_system", "can UPDATE a non-lifecycle column"},
		{"REVOKE UPDATE (state) ON jobs FROM draqen_app", "GRANT UPDATE (state) ON jobs TO draqen_app", "draqen_app lacks UPDATE"},
		{"REVOKE SELECT ON job_kinds FROM draqen_app", "GRANT SELECT ON job_kinds TO draqen_app", "draqen_app lacks SELECT on job_kinds"},
		{"ALTER TABLE jobs NO FORCE ROW LEVEL SECURITY", "ALTER TABLE jobs FORCE ROW LEVEL SECURITY", "ENABLE and FORCE"},
		{"DROP POLICY system_claim_read ON jobs", "CREATE POLICY system_claim_read ON jobs FOR SELECT TO draqen_system USING (true)", "no SELECT policy"},
		{"GRANT draqen_app TO draqen_system", "REVOKE draqen_app FROM draqen_system", "member of draqen_app"},
		{"REVOKE EXECUTE ON FUNCTION ops.system_job_payload(uuid, text) FROM draqen_system", "GRANT EXECUTE ON FUNCTION ops.system_job_payload(uuid, text) TO draqen_system", "system_job_payload"},
		{"ALTER FUNCTION ops.system_job_payload(uuid, text) SECURITY INVOKER", "ALTER FUNCTION ops.system_job_payload(uuid, text) SECURITY DEFINER", "SECURITY DEFINER"},
	} {
		if _, err := admin.Exec(ctx, m.break_); err != nil {
			t.Fatalf("%s: %v", m.break_, err)
		}
		err := queue.CheckRoleContract(ctx, connect(t, sys))
		if _, e := admin.Exec(ctx, m.fix); e != nil {
			t.Fatalf("%s: %v", m.fix, e)
		}
		if !errors.Is(err, queue.ErrRoleContract) || !strings.Contains(err.Error(), m.want) {
			t.Errorf("%s: got %v, want a violation mentioning %q", m.break_, err, m.want)
		}
	}
	if err := queue.CheckRoleContract(ctx, connect(t, sys)); err != nil {
		t.Fatalf("contract not restored: %v", err)
	}
}

// With the real shape of the roles, the system role cannot read a tenant payload and draqen_app cannot read another workspace's rows.
func TestSystemRoleCannotReadPayloadAndAppIsTenantScoped(t *testing.T) {
	admin, app, sys := startPG(t)
	ctx := context.Background()
	a, b, id := uuid.New(), uuid.New(), uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO jobs (id, workspace_id, queue, kind, payload, state, locked_by) VALUES ($1, $2, 'jobs-bulk', 'test.noop', '{"s":"SECRET-A"}', 'running', 'tok')`, id, a); err != nil {
		t.Fatal(err)
	}
	sc := connect(t, sys)
	for _, q := range []string{`SELECT payload FROM jobs`, `SELECT * FROM jobs`, `SELECT count(*) FROM jobs WHERE payload IS NOT NULL`, `UPDATE jobs SET payload = '{}'`, `UPDATE jobs SET workspace_id = workspace_id`} {
		if _, err := sc.Exec(ctx, q); err == nil || !strings.Contains(err.Error(), "42501") {
			t.Errorf("system role ran %q: %v", q, err)
		}
	}
	var got *string
	if err := sc.QueryRow(ctx, `SELECT ops.system_job_payload($1, 'tok')`, id).Scan(&got); err != nil || got != nil {
		t.Fatalf("the payload function returned a tenant payload: %v %v", got, err)
	}
	ac := connect(t, app)
	if _, err := ac.Exec(ctx, `SELECT set_config('app.workspace_id', $1, false)`, b.String()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := ac.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE workspace_id = $1`, a).Scan(&n); err != nil || n != 0 {
		t.Fatalf("workspace B reads %d rows of A: %v", n, err)
	}
}
