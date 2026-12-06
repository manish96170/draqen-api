//go:build dbtest

package events

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The catch-up read is bounded by the workspace and a creation-time window, so PostgreSQL prunes the daily partitions of outbox and reads the workspace
// through the unique index that starts with workspace_id; no new index is needed. The plan is checked here and logged (go test -v) for the PR.
func TestCatchUpReadPrunesPartitions(t *testing.T) {
	admin, _ := startPG(t)
	ctx := context.Background()
	ws := uuid.New()
	for _, day := range []string{"2026-11-25", "2026-12-01", "2026-12-05"} {
		if _, err := admin.Exec(ctx, `INSERT INTO outbox (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
 SELECT gen_random_uuid(), (($2::text)::date + time '12:00' + i * interval '1 second')::timestamptz, $1, i, 0, 'issue.created', 'issue', gen_random_uuid(), 'k', '{events-index}', '{}', 'ik' || $2::text || i
 FROM generate_series(1, 300) i`, ws, day); err != nil {
			t.Fatal(err)
		}
	}
	// the day of the window also holds the rows of 200 other workspaces
	if _, err := admin.Exec(ctx, `INSERT INTO outbox (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
 SELECT gen_random_uuid(), ('2026-12-01'::date + time '12:00' + (i % 3000) * interval '1 second')::timestamptz, w, i, 0, 'issue.created', 'issue', gen_random_uuid(), 'k', '{events-rules}', '{}', 'ok' || w || i
 FROM generate_series(1, 200) w2, LATERAL (SELECT ('00000000-0000-4000-8000-' || lpad(w2::text, 12, '0'))::uuid w) q, generate_series(1, 250) i`); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "ANALYZE outbox"); err != nil {
		t.Fatal(err)
	}
	mid := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).UnixMicro()
	rows, err := admin.Query(ctx, "EXPLAIN (COSTS OFF) "+catchupSQL, ws, 10, 0, mid, 200, 0, mid+60_000_000, 200, "", mid-catchupSkew.Microseconds(), mid+60_000_000+catchupSkew.Microseconds(), []string{"events-index"})
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, l)
	}
	text := strings.Join(plan, "\n")
	t.Log("\n" + text)
	if !strings.Contains(text, "Index") && !strings.Contains(text, "Bitmap") {
		t.Fatalf("the workspace must be read through an index, not by scanning the day:\n%s", text)
	}
	if !strings.Contains(text, "outbox_2026_12_01") || strings.Contains(text, "outbox_2026_11_25") || strings.Contains(text, "outbox_2026_12_05") || strings.Contains(text, "outbox_default") {
		t.Fatalf("only the partition of the window may be read:\n%s", text)
	}
}
