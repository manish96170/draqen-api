//go:build dbtest

package roles

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// u67Now is the fake time of every U67 test: 2026-12-09 10:00 UTC. The bootstrap windows end 2026-12-23 (daily) and 2027-02 (monthly).
var u67Now = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

const u67Outbox = `INSERT INTO outbox (id, created_at, workspace_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
  VALUES (gen_random_uuid(), $1, '11111111-1111-1111-1111-111111111111', 0, 'x', 'x', gen_random_uuid(), 'k', '{}', '{}', gen_random_uuid()::text)`

func u67Creator(e *env, t testing.TB, user string, now time.Time) *partitions.Creator {
	return &partitions.Creator{Clock: clock.Fake(now), DB: e.conn(t, user, "draqen")}
}

func u67Run(t *testing.T, e *env, now time.Time) partitions.Result {
	t.Helper()
	res, err := u67Creator(e, t, "draqen_migrate", now).Run(context.Background())
	if err != nil {
		t.Fatalf("partition job: %v", err)
	}
	return res
}

// u67Home returns the partition a row of outbox sits in (read as the superuser, which bypasses FORCE RLS).
func u67Home(t *testing.T, e *env, at time.Time) string {
	t.Helper()
	su := e.conn(t, "postgres", "draqen")
	var rel string
	if err := su.QueryRow(context.Background(), `SELECT tableoid::regclass::text FROM outbox WHERE created_at = $1`, at).Scan(&rel); err != nil {
		t.Fatalf("home of %v: %v", at, err)
	}
	return rel
}

func u67Insert(e *env, t *testing.T, at time.Time) error {
	_, err := e.conn(t, "postgres", "draqen").Exec(context.Background(), u67Outbox, at)
	return err
}

func u67Gate(t *testing.T, e *env, parent string) (rows int64, state string) {
	t.Helper()
	err := e.conn(t, "draqen_app", "draqen").QueryRow(context.Background(), `SELECT default_rows, state FROM partition_gate WHERE parent_table = $1`, parent).Scan(&rows, &state)
	if err != nil && err != pgx.ErrNoRows {
		t.Fatal(err)
	}
	return rows, state
}
