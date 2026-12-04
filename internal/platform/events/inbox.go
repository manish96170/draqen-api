package events

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrInboxIsolation: the claim needs READ COMMITTED (a repeatable-read snapshot would not see a claim committed while it waited for the lock).
var ErrInboxIsolation = errors.New("events: consumer inbox claim needs a READ COMMITTED transaction")

// The primary key of consumer_inbox contains processed_at, so a conflict clause cannot dedupe (U80 M01). The claim therefore takes a
// transaction-scoped lock on (consumer, event) in one statement and, in the next one (a fresh READ COMMITTED snapshot, so a claim that
// committed while this one waited is seen), inserts only when no claim of the last 48 hours exists (the 2-day retention of the table, data-model/06 DEC-3; the definer function of migration 650 has the same window).
const (
	inboxFnSQL = `SELECT ops.claim_consumer_inbox($1, $2)`
	inboxLock  = `SELECT current_setting('transaction_isolation') FROM (SELECT pg_advisory_xact_lock(hashtextextended('inbox:' || $1::text || ':' || $2::text, 0))) l`
	inboxSQL   = `INSERT INTO consumer_inbox (consumer, event_id, workspace_id)
 SELECT $1, $2, $3 WHERE NOT EXISTS (SELECT 1 FROM consumer_inbox WHERE consumer = $1 AND event_id = $2 AND processed_at > now() - interval '48 hours')`
)

// Inbox claims (consumer, eventID) in the transaction tx; first is false when the claim already exists (a redelivery). The claim commits or
// rolls back with the caller's work, so a crash between claim and handler leaves no claim. The row carries the workspace of the transaction.
func Inbox(ctx context.Context, tx db.Tx, consumer string, eventID uuid.UUID) (first bool, err error) {
	ti, ok := db.TxInfoFrom(ctx)
	if !ok || tx == nil {
		return false, ErrNoTxContext
	}
	if consumer == "" || eventID == uuid.Nil {
		return false, bad("inbox claim needs a consumer name and an event id")
	}
	if ti.Workspace != uuid.Nil { // draqen_app has no access to the table: the definer function claims for the context workspace
		var first bool
		if err = sqlRow(ctx, tx, inboxFnSQL, consumer, eventID).Scan(&first); err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "25000" {
				return false, ErrInboxIsolation
			}
			return false, failure("inbox claim", err)
		}
		return first, nil
	}
	var lvl string
	if err = sqlRow(ctx, tx, inboxLock, consumer, eventID).Scan(&lvl); err != nil {
		return false, failure("inbox lock", err)
	}
	if lvl != "read committed" {
		return false, ErrInboxIsolation
	}
	n, err := sqlExec(ctx, tx, inboxSQL, consumer, eventID, nilUUID(ti.Workspace))
	if err != nil {
		return false, failure("inbox claim", err)
	}
	return n == 1, nil
}
