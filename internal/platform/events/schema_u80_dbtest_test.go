//go:build dbtest

package events

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var tenantTables = []string{"workspace_sync", "outbox", "change_log", "consumer_inbox", "audit_log", "audit_payloads"}

func TestU80RLSEnabledForcedAndUnique(t *testing.T) {
	admin, _ := startPG(t)
	ctx := context.Background()
	for _, tb := range tenantTables {
		var rls, force, uniq bool
		err := admin.QueryRow(ctx, `SELECT c.relrowsecurity, c.relforcerowsecurity,
 EXISTS (SELECT 1 FROM pg_constraint k WHERE k.conrelid = c.oid AND k.contype = 'u'
   AND (SELECT array_agg(a.attname::text ORDER BY a.attname) FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attnum = ANY (k.conkey)) = ARRAY['id','workspace_id'])
 FROM pg_class c WHERE c.oid = to_regclass($1)`, tb).Scan(&rls, &force, &uniq)
		if err != nil || !rls || !force || !uniq {
			t.Errorf("%s: rls=%v force=%v unique(workspace_id,id)=%v err=%v", tb, rls, force, uniq, err)
		}
	}
	var n int
	_ = admin.QueryRow(ctx, "SELECT count(*) FROM information_schema.columns WHERE table_name = 'outbox_relay_state' AND column_name = 'workspace_id'").Scan(&n)
	if n != 0 {
		t.Fatal("outbox_relay_state is an instance table and must not carry workspace_id")
	}
}

// tenantTx runs fn in a transaction of draqen_app with the workspace GUC set (as app.set_context does) and rolls back.
func tenantTx(t *testing.T, admin *pgx.Conn, dsn string, ws uuid.UUID, fn func(ctx context.Context, tx pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	if _, err := admin.Exec(ctx, "GRANT SELECT, INSERT ON ALL TABLES IN SCHEMA public TO draqen_app"); err != nil {
		t.Fatal(err)
	}
	c, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	tx, err := c.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true), set_config('app.user_id', $2, true), set_config('app.actor_type', 'user', true)", ws.String(), uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	fn(ctx, tx)
}

func TestU80ForeignWorkspaceRefusedOnEveryTenantTable(t *testing.T) {
	admin, dsn := startPG(t)
	ins := map[string]string{
		"workspace_sync": "INSERT INTO workspace_sync (workspace_id) VALUES ($1)",
		"outbox":         "INSERT INTO outbox (id, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key) VALUES (gen_random_uuid(), $1, 0, 'x', 'x', gen_random_uuid(), 'k', '{}', '{}', 'k')",
		"change_log":     "INSERT INTO change_log (workspace_id, sync_id, seq, entity_type, entity_id, action, scope, audience, channels) VALUES ($1, 1, 0, 'Issue', gen_random_uuid(), 'create', '{}', '{}', '{}')",
		"consumer_inbox": "INSERT INTO consumer_inbox (consumer, event_id, workspace_id) VALUES ('c', gen_random_uuid(), $1)",
		"audit_log":      "INSERT INTO audit_log (id, workspace_id, payload_hash, actor_type, action, category) VALUES (gen_random_uuid(), $1, '\\x00', 'user', 'a', 'config')",
		"audit_payloads": "INSERT INTO audit_payloads (id, workspace_id) VALUES (gen_random_uuid(), $1)",
	}
	for _, tb := range tenantTables {
		tenantTx(t, admin, dsn, ws1, func(ctx context.Context, tx pgx.Tx) {
			if _, err := tx.Exec(ctx, ins[tb], ws1); err != nil {
				t.Errorf("%s: own workspace refused: %v", tb, err)
			}
			if _, err := tx.Exec(ctx, "SAVEPOINT s"); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, ins[tb], ws2); err == nil || !strings.Contains(err.Error(), "row-level security") {
				t.Errorf("%s: foreign workspace accepted or wrong error: %v", tb, err)
			}
		})
	}
}

func TestU80AuditWriteAndAppendOnly(t *testing.T) {
	admin, dsn := startPG(t)
	tenantTx(t, admin, dsn, ws1, func(ctx context.Context, tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `SELECT audit.write('role.published', 'security', 'success', 'role', gen_random_uuid(), '{"v":1}')`); err != nil {
			t.Fatal(err)
		}
		var actor, cat string
		var sealed *string
		var payloads int
		if err := tx.QueryRow(ctx, "SELECT actor_type, category, sealed_at::text, (SELECT count(*) FROM audit_payloads) FROM audit_log").Scan(&actor, &cat, &sealed, &payloads); err != nil {
			t.Fatal(err)
		}
		if actor != "user" || cat != "security" || sealed != nil || payloads != 1 {
			t.Fatalf("actor=%s category=%s sealed=%v payloads=%d", actor, cat, sealed, payloads)
		}
	})
	// the trigger binds every role, superuser included: the checks run on the admin connection
	ctx := context.Background()
	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true)", ws1.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT audit.write('role.published', 'log', 'success', NULL, NULL, '{"v":1}')`); err != nil {
		t.Fatal(err)
	}
	for name, q := range map[string]string{
		"update action":    "UPDATE audit_log SET action = 'x'",
		"delete":           "DELETE FROM audit_log",
		"truncate":         "TRUNCATE audit_log",
		"half-seal":        "UPDATE audit_log SET row_hash = '\\x01', sealed_at = now(), action = 'y'",
		"unseal":           "UPDATE audit_log SET sealed_at = now(); UPDATE audit_log SET sealed_at = NULL",
		"reseal with data": "UPDATE audit_log SET workspace_seq = 1; UPDATE audit_log SET workspace_seq = 2",
	} {
		if _, err := tx.Exec(ctx, "SAVEPOINT p"); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, q); err == nil {
			t.Errorf("%s was accepted on audit_log", name)
		}
		if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT p"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE audit_log SET workspace_seq = 1, prev_hash = '\\x00', row_hash = '\\x01', sealed_at = now()"); err != nil {
		t.Errorf("the sealing update (NULL to value) was refused: %v", err)
	}
	tenantTx(t, admin, dsn, ws1, func(ctx context.Context, tx pgx.Tx) {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.workspace_id', '', true)"); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SELECT audit.write('a', 'log', 'success', NULL, NULL, NULL)`); err == nil {
			t.Error("audit.write without a workspace in the transaction was accepted")
		}
	})
}
