package events

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const stub = "events: not implemented (F00-U12, U13)"

// Begin starts the emission unit of tx. Nothing is allocated here or in Emit; the sync_id is allocated by Seal (see Emitter).
func Begin(ctx context.Context, tx db.Tx, opts UnitOpts) *Unit { panic(stub) }

// From returns the Unit stored on tx (created lazily; compat path of the outbox aliases).
func From(tx db.Tx) *Unit { panic(stub) }

// Emit stages ev: when ev.Audit is set audit.write runs now (before any allocation); the other rows are written by Seal.
func (u *Unit) Emit(ctx context.Context, ev Event) error { panic(stub) }

// Seal allocates the sync_id once (lock-order step 8) and writes the staged history, outbox and change_log rows (coalesced per entity; seq increments).
func (u *Unit) Seal(ctx context.Context) (int64, error) { panic(stub) }

// SyncID returns the allocated id; sealed is false before Seal.
func (u *Unit) SyncID() (int64, bool) { panic(stub) }

func (u *Unit) ChangeGroupID() uuid.UUID { panic(stub) }

// Flush seals a unit that staged events and was not sealed; the db.WithTx wrapper calls it if a Unit was begun.
func (u *Unit) Flush(ctx context.Context) error { panic(stub) }

// AuditOnly writes an audit row without a sync_id (denied checks, reads); ErrSealed after Seal.
func (u *Unit) AuditOnly(ctx context.Context, a AuditRow) error { panic(stub) }

// Idempotency-key constructors of events.md section 1.5.
func IKVersion(entityID uuid.UUID, version int) string { panic(stub) }

func IKSync(syncID int64, seq int) string { panic(stub) }

func IKExternal(source, id string) string { panic(stub) }

func IKTimer(due time.Time, name string) string { panic(stub) }

// IKAudit takes variadic parts because the doc spells it IKAudit(...).
func IKAudit(parts ...string) string { panic(stub) }

// Register adds a consumer; worker boot loads all registered consumers for the queues it serves.
func Register(c Consumer) { panic(stub) }

// Inbox claims (consumer, eventID) in consumer_inbox; first is false when already claimed.
func Inbox(ctx context.Context, tx db.Tx, consumer string, eventID uuid.UUID) (first bool, err error) {
	panic(stub)
}
