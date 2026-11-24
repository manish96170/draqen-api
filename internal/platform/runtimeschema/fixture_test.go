package runtimeschema

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// idempotencyFixture is every column of the idempotency_keys DDL that the U17 dbtests loaded before this migration existed (type, nullability).
var idempotencyFixture = map[string][2]string{
	"workspace_id": {"uuid", "NO"}, "credential_ref": {"text", "NO"}, "scope": {"text", "NO"}, "key": {"text", "NO"}, "request_hash": {"bytea", "NO"},
	"actor_id": {"uuid", "YES"}, "state": {"text", "NO"}, "claimed_until": {"timestamp with time zone", "YES"}, "generation": {"bigint", "NO"},
	"applied": {"boolean", "NO"}, "response_status": {"smallint", "YES"}, "resource_ref": {"uuid", "YES"}, "last_sync_id": {"bigint", "YES"},
	"change_group_id": {"uuid", "YES"}, "etag": {"text", "YES"}, "chunk_results": {"jsonb", "YES"}, "response_body": {"jsonb", "YES"},
	"response_headers": {"jsonb", "YES"}, "response_withheld": {"boolean", "NO"}, "created_at": {"timestamp with time zone", "NO"},
	"expires_at": {"timestamp with time zone", "NO"},
}

func TestIdempotencyKeysMatchesTheU17Fixture(t *testing.T) {
	d := testkit.NewDB(t)
	rows, err := d.Pool().Query(context.Background(), `SELECT column_name, data_type, is_nullable FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'idempotency_keys'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string][2]string{}
	for rows.Next() {
		var c, ty, nl string
		if err := rows.Scan(&c, &ty, &nl); err != nil {
			t.Fatal(err)
		}
		got[c] = [2]string{ty, nl}
	}
	for c, want := range idempotencyFixture {
		if got[c] != want {
			t.Errorf("column %s: migration %v, fixture %v", c, got[c], want)
		}
	}
	if extra := len(got) - len(idempotencyFixture); extra != 1 || got["id"][0] != "uuid" {
		t.Errorf("expected exactly the surrogate id as extra column, got %d extra: %v", extra, got)
	}
}
