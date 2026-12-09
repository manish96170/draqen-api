//go:build dbtest

package security

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// the app role writes the audit log only through audit.write, so the append-only checks seed through the owner step
const auditInsert = `INSERT INTO public.audit_log (id, created_at, workspace_id, payload_hash, actor_type, action, category)
 VALUES (gen_random_uuid(), '2026-11-24 12:00:00+00', $1::uuid, decode('00', 'hex'), 'system', 'probe', 'config')`

// ownerAs runs one owner statement inside a tenant transaction (simple protocol: one implicit transaction), so row triggers can fire.
func ownerAs(e env, ws, stmt string) error {
	if e.owner == nil {
		return errors.New("no owner step in this environment")
	}
	return e.owner(`SELECT set_config('app.workspace_id', '` + ws + `', true), set_config('app.user_id', '` + suiteUser + `', true); ` + stmt)
}

func TestAuditLogIsAppendOnly(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	ctx := context.Background()
	if err := seedStmt(ctx, e, stmt{sql: auditInsert, owner: true}, wsA); err != nil {
		t.Fatal(state(err))
	}
	if n, err := count(e, wsA, `SELECT count(*) FROM public.audit_log`); err != nil || n != 1 {
		t.Fatalf("append failed: %d %v", n, err)
	}
	for _, stmt := range []string{
		`UPDATE public.audit_log SET action = 'x'`, `DELETE FROM public.audit_log`, `TRUNCATE public.audit_log`,
	} {
		err := inTx(e.pool, wsA, false, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, stmt); return err })
		if state(err) != "42501" {
			t.Errorf("app role: %q must be refused with 42501 (privilege), got %q", stmt, state(err))
		}
	}
	// the owner is held back by the trigger, not only by missing grants
	for _, stmt := range []string{
		`UPDATE public.audit_log SET action = 'x'`, `DELETE FROM public.audit_log`,
		`UPDATE public.audit_log SET sealed_at = now()`,
		`UPDATE public.audit_log SET workspace_seq = 1, sealed_at = now(), row_hash = decode(repeat('00', 31), 'hex')`,
	} {
		if err := ownerAs(e, wsA, stmt); state(err) != "42501" {
			t.Errorf("owner: %q must be refused by the append-only trigger (42501), got %q", stmt, state(err))
		}
	}
	if err := e.owner(`TRUNCATE public.audit_log`); state(err) != "42501" {
		t.Errorf("owner TRUNCATE must be refused by the statement trigger, got %q", state(err))
	}
	if n, _ := count(e, wsA, `SELECT count(*) FROM public.audit_log`); n != 1 {
		t.Fatalf("row count changed to %d", n)
	}
	if n, _ := count(e, wsB, `SELECT count(*) FROM public.audit_log`); n != 0 {
		t.Fatalf("tenant B sees %d audit rows", n)
	}
}

// TestAuditAppendOnlyFailsWithoutTrigger is the self-test: with the guard removed the owner can rewrite history, and the check notices.
func TestAuditAppendOnlyFailsWithoutTrigger(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	if err := seedStmt(context.Background(), e, stmt{sql: auditInsert, owner: true}, wsA); err != nil {
		t.Fatal(state(err))
	}
	if err := e.owner(`DROP TRIGGER audit_log_immutable ON public.audit_log`); err != nil {
		t.Fatal(err)
	}
	if err := ownerAs(e, wsA, `UPDATE public.audit_log SET action = 'x'`); err != nil {
		t.Fatal("expected the unguarded update to succeed, proving the append-only test would catch the missing trigger")
	}
}
