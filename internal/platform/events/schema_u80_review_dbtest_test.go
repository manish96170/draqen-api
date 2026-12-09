//go:build dbtest

package events

import (
	"context"
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestU80LogTablesArePartitionedWithDefaultAndRegistry(t *testing.T) {
	admin, _ := startPG(t)
	ctx := context.Background()
	for _, tb := range []string{"outbox", "consumer_inbox", "change_log", "audit_log", "audit_payloads"} {
		var kind string
		var dated, def, reg int
		err := admin.QueryRow(ctx, `SELECT c.relkind::text,
 (SELECT count(*) FROM pg_inherits i JOIN pg_class p ON p.oid = i.inhrelid WHERE i.inhparent = c.oid AND p.relname <> $1 || '_default'),
 (SELECT count(*) FROM pg_inherits i JOIN pg_class p ON p.oid = i.inhrelid WHERE i.inhparent = c.oid AND p.relname = $1 || '_default'),
 (SELECT count(*) FROM partition_registry r WHERE r.parent_table = $1)
 FROM pg_class c WHERE c.oid = to_regclass($1)`, tb).Scan(&kind, &dated, &def, &reg)
		if err != nil || kind != "p" || dated < 4 || def != 1 || reg != dated+1 {
			t.Errorf("%s: relkind=%s dated=%d default=%d registry=%d err=%v", tb, kind, dated, def, reg, err)
		}
	}
	// a row beyond the bootstrap window lands in the DEFAULT partition and a whole dated partition can be dropped without touching it
	if _, err := admin.Exec(ctx, `INSERT INTO outbox (id, created_at, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
 VALUES (gen_random_uuid(), '2040-01-01', NULL, 0, 'x', 'x', gen_random_uuid(), 'k', '{}', '{}', 'k')`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM ONLY outbox_default").Scan(&n); err != nil || n != 1 {
		t.Fatalf("default partition holds %d rows (err %v), want 1", n, err)
	}
	if _, err := admin.Exec(ctx, "DROP TABLE outbox_2026_11_22"); err != nil {
		t.Fatalf("a dated partition cannot be dropped alone: %v", err)
	}
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM outbox").Scan(&n); err != nil || n != 1 {
		t.Fatalf("outbox holds %d rows after the drop (err %v)", n, err)
	}
}

func TestU80AuditMetadataIsIdsAndEnumsOnly(t *testing.T) {
	admin, dsn := startPG(t)
	good := []string{`{"v":1,"via":"api","reason":"role_change","restricted":true,"level_id":"6f1e2c3a-0000-4000-8000-000000000001"}`, `{}`}
	bad := []string{
		`{"email":"test@example.invalid"}`, `{"reason":"test@example.invalid"}`, `{"reason":"free text about a person"}`, `{"via":{"a":"b"}}`,
		`{"v":2}`, `{"restricted":"yes"}`, `{"level_id":"not-a-uuid"}`, `[1]`, `"x"`, `{"via":["a"]}`, `{"password":"x"}`,
	}
	tenantTx(t, admin, dsn, ws1, func(ctx context.Context, tx pgx.Tx) {
		for _, m := range good {
			if _, err := tx.Exec(ctx, "SELECT audit.write('a', 'log', 'success', NULL, NULL, $1::jsonb)", m); err != nil {
				t.Errorf("metadata %s refused: %v", m, err)
			}
		}
		for _, m := range bad {
			if _, err := tx.Exec(ctx, "SAVEPOINT m"); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, "SELECT audit.write('a', 'log', 'success', NULL, NULL, $1::jsonb)", m); err == nil {
				t.Errorf("hostile metadata %s was stored", m)
			}
			if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT m"); err != nil {
				t.Fatal(err)
			}
		}
		var leaked int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE metadata::text LIKE '%example.invalid%' OR metadata::text LIKE '%free text%'").Scan(&leaked); err != nil || leaked != 0 {
			t.Fatalf("personal text reached audit_log.metadata: %d rows (err %v)", leaked, err)
		}
	})
}

func TestU80PayloadHashCoversThePersistedRow(t *testing.T) {
	admin, _ := startPG(t)
	ctx := context.Background()
	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT set_config('app.workspace_id', $1, true)", ws1.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT audit.write('a', 'log', 'success', NULL, NULL, '{}')"); err != nil {
		t.Fatal(err)
	}
	var canon string
	var got []byte
	if err := tx.QueryRow(ctx, `SELECT audit.payload_canonical(p), l.payload_hash FROM audit_payloads p JOIN audit_log l ON l.id = p.id AND l.created_at = p.created_at`).Scan(&canon, &got); err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256([]byte(canon))
	if string(got) != string(want[:]) {
		t.Fatalf("payload_hash %x is not sha256 of the persisted payload row %s", got, canon)
	}
}

func TestU80PayloadCanonicalGolden(t *testing.T) {
	admin, _ := startPG(t)
	var got string
	err := admin.QueryRow(context.Background(), `SELECT audit.payload_canonical(ROW('11111111-1111-4111-8111-111111111111', '2026-11-22 10:00:00.123456+00', '22222222-2222-4222-8222-222222222222', 'A "B"', NULL, '10.0.0.1', 'ua', NULL, NULL, NULL)::audit_payloads)`).Scan(&got)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"actor_label":"A \"B\"","after":null,"before":null,"created_at":"2026-11-22T10:00:00.123456Z","erased_at":null,"id":"11111111-1111-4111-8111-111111111111","ip":"10.0.0.1","target_label":null,"user_agent":"ua","workspace_id":"22222222-2222-4222-8222-222222222222"}`
	if got != want {
		t.Fatalf("canonical form\n got %s\nwant %s", got, want)
	}
	// before and after are canonicalised by audit.canon_json since U69 (keys in UTF-16 order, integers only); a fraction has no canonical form
	if err := admin.QueryRow(context.Background(), `SELECT audit.payload_canonical(ROW('11111111-1111-4111-8111-111111111111', '2026-11-22 10:00:00.123456+00', '22222222-2222-4222-8222-222222222222', NULL, NULL, NULL, NULL, '{"b":[1,2.0],"a":"x"}', NULL, NULL)::audit_payloads)`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"after":null,"before":{"a":"x","b":[1,2]}`) {
		t.Fatalf("before not canonicalised: %s", got)
	}
	if _, err := admin.Exec(context.Background(), `SELECT audit.payload_canonical(ROW(gen_random_uuid(), now(), gen_random_uuid(), NULL, NULL, NULL, NULL, '{"a":1.5}', NULL, NULL)::audit_payloads)`); err == nil {
		t.Fatal("a fraction was canonicalised")
	}
}
