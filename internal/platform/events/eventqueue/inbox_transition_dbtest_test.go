//go:build dbtest

package eventqueue_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// claimBody reads the reviewed function text from a migration file: from the first CREATE ... FUNCTION ops.claim_consumer_inbox to its closing $f$;.
func claimBody(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile("../../../../db/migrations/platform/" + file)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, "FUNCTION ops.claim_consumer_inbox")
	open := i + strings.Index(s[i:], "$f$") + 3
	end := open + strings.Index(s[open:], "$f$;") + 4
	return "CREATE OR REPLACE " + s[i:end]
}

// U85-R1-01: during the transition the contract accepts the reviewed body of migration 520 (24 hours) and the one of migration 650 (48 hours),
// and nothing else: a binary shipped before the migration runs on the old body, one shipped after it on the new body, and a rollback of the
// migration keeps the relay and the dispatcher alive. Any other body is refused (fail closed).
func TestRoleContractAcceptsBothReviewedClaimBodies(t *testing.T) {
	for name, file := range map[string]string{"520": "20260101000520_limiter_relay_grants.sql", "650": "20260101000650_consumer_inbox_window.sql"} {
		t.Run(name, func(t *testing.T) {
			e := startPG(t)
			if _, err := e.admin.Exec(context.Background(), claimBody(t, file)); err != nil {
				t.Fatal(err)
			}
			if err := check(t, e); err != nil {
				t.Fatalf("the reviewed body of %s must satisfy the contract: %v", name, err)
			}
		})
	}
	e := startPG(t)
	if _, err := e.admin.Exec(context.Background(), strings.Replace(claimBody(t, "20260101000650_consumer_inbox_window.sql"), "48 hours", "72 hours", 1)); err != nil {
		t.Fatal(err)
	}
	if err := check(t, e); err == nil || !strings.Contains(err.Error(), "ops.claim_consumer_inbox") {
		t.Fatalf("a body with another window must be refused, got %v", err)
	}
}

// U85-R1-02: a claim exactly 48 hours old (processed_at equal to the transaction's now() minus 48 hours) is outside the window on both paths:
// the window is "newer than 48 hours" (exclusive), as the retention drop rule (range_to <= now() - 48 hours) already removes such a partition.
func TestInboxWindowBoundaryIsExclusive(t *testing.T) {
	for name, system := range map[string]bool{"workspace": false, "system": true} {
		t.Run(name, func(t *testing.T) {
			e := startPG(t)
			d, id, ws := e.open(t), uuid.New(), uuid.New()
			o := db.TxOptions{Workspace: ws}
			if system {
				o = db.TxOptions{System: true}
			}
			var first bool
			err := d.WithTx(context.Background(), o, func(ctx context.Context, tx db.Tx) error {
				var now time.Time
				if err := tx.QueryRow(ctx, "SELECT now()").Scan(&now); err != nil {
					return err
				}
				var w any
				if !system {
					w = ws
				}
				if _, err := e.admin.Exec(ctx, "INSERT INTO consumer_inbox (consumer, event_id, workspace_id, processed_at) VALUES ('c', $1, $2, $3)", id, w, now.Add(-48*time.Hour)); err != nil {
					return err
				}
				var err error
				first, err = events.Inbox(ctx, tx, "c", id)
				return err
			})
			if err != nil || !first {
				t.Fatalf("exactly 48 hours old: first=%v err=%v, want a new claim", first, err)
			}
		})
	}
}
