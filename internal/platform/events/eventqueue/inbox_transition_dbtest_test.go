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

// U85-R2-02: the contract pins ONLY the 48 hour body of migration 650. The 24 hour body of migration 520 put back on the migrated schema (a revert, a
// stale deploy) is refused like any other body, so a 36 hour duplicate can never run behind a passing check; so is a body with another window.
func TestRoleContractPinsOnlyTheMigratedClaimBody(t *testing.T) {
	const mig650 = "20260101000650_consumer_inbox_window.sql"
	for name, body := range map[string]string{
		"650 body":   claimBody(t, mig650),
		"520 body":   claimBody(t, "20260101000520_limiter_relay_grants.sql"),
		"72h window": strings.Replace(claimBody(t, mig650), "48 hours", "72 hours", 1),
	} {
		t.Run(name, func(t *testing.T) {
			e := startPG(t)
			if _, err := e.admin.Exec(context.Background(), body); err != nil {
				t.Fatal(err)
			}
			err := check(t, e)
			if name == "650 body" && err != nil {
				t.Fatalf("the migrated body must satisfy the contract: %v", err)
			}
			if name != "650 body" && (err == nil || !strings.Contains(err.Error(), "ops.claim_consumer_inbox")) {
				t.Fatalf("%s must be refused, got %v", name, err)
			}
		})
	}
}

// U85-R1-02: a claim exactly 48 hours old (processed_at equal to the transaction's now() minus 48 hours) is outside the window on both paths:
// the window is "newer than 48 hours" (exclusive), a decision proposed to the owner. (A partition upper bound is exclusive, so a row at the cutoff is still stored; the claim just ignores it.)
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
