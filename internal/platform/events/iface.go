package events

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

type EntityRef struct {
	Type    string
	ID      uuid.UUID
	Key     string
	Version *int
}

// Scope carries routing hints.
type Scope struct{ TeamID, ProjectID, IssueID, CustomerID, UserID uuid.UUID }

// Audience is computed by the emitter from the entity snapshot (events.md section 2).
type Audience struct {
	Internal  bool
	UserIDs   []uuid.UUID
	TeamIDs   []uuid.UUID
	Customers []uuid.UUID
}

// IssueEventRow is built by module issues (sync_id and seq are filled in by Emit).
type IssueEventRow struct {
	IssueID uuid.UUID
	Kind    string
	Data    json.RawMessage
}

// AuditRow is written through audit.write() (hash chain); required when eventcat marks the type AU.
type AuditRow struct {
	Action, Outcome, Level string
	Target                 EntityRef
	Details                map[string]any
}

// ChangeSpec describes the change_log row: Action is create|update|remove.
type ChangeSpec struct {
	EntityType string
	Action     string
	Channels   []string
}

type Event struct {
	Type           string // catalogue name, validated against gen/eventcat
	Entity         EntityRef
	Scope          Scope
	Payload        any // marshalled once; > 16 KB text truncated, > 200 KB spills to S3 payload_ref
	UpdatedFrom    map[string]any
	Visibility     string // "internal" | "customer"
	Audience       Audience
	InternalFields []string
	Suppress       []string
	Ctx            *EventCtx // additive (R2-S2, F19 RULE-13): nil means the producer gave no security context, see envelope_ctx.go
	IdempotencyKey string
	OccurredAt     time.Time // zero -> clock.From(ctx).Now()
	Issue          *IssueEventRow
	Audit          *AuditRow
	Change         *ChangeSpec
}

// UnitOpts: Workspace defaults to the actor's. A Unit lives in one transaction, so a bulk path (one chunk per tx) gets one sync_id per chunk
// by beginning one Unit per chunk. Construct with keyed fields only.
type UnitOpts struct {
	Workspace     uuid.UUID
	ChangeGroupID uuid.UUID
}

// ErrSealed is returned by Emit and AuditOnly after Seal: the sync_id is the last allocation of the transaction (02 3.1, DEC-2).
var ErrSealed = errors.New("events: unit already sealed, no further emit or audit write in this transaction")

// Unit is the emission unit of one transaction (opaque; the struct is declared in unit.go).
// Emitter is the staged emission protocol of a Unit (lock-order steps 6 and 8 of 02 3.1):
//
//	Emit / AuditOnly   stage: validate; write audit.write immediately (step 6); buffer history, outbox and change_log rows; NO sync_id yet.
//	Seal               step 8: allocate the one sync_id (syncid.NextSyncID) as the last locking statement, then insert the buffered
//	                   history, outbox and change_log rows (only inserts may follow). Idempotent: later calls return the same id.
//	Flush              called by the db.WithTx wrapper: Seal when anything was staged and not yet sealed, else a no-op.
type Emitter interface {
	Emit(ctx context.Context, ev Event) error
	AuditOnly(ctx context.Context, a AuditRow) error
	Seal(ctx context.Context) (syncID int64, err error)
	SyncID() (syncID int64, sealed bool)
	ChangeGroupID() uuid.UUID
	Flush(ctx context.Context) error
}

var _ Emitter = (*Unit)(nil)

// Envelope is the event envelope of events.md section 2.
type Envelope struct {
	ID          uuid.UUID
	Type        string
	WorkspaceID uuid.UUID
	Entity      EntityRef
	OccurredAt  time.Time
	ChainID     uuid.UUID
	ChainDepth  int
	Payload     json.RawMessage
	Meta        EnvelopeMeta // additive: everything else of the stored envelope (F19 line 45, R2-S2), see envelope_meta.go
}

type Relay interface {
	Run(ctx context.Context) error
	Sweep(ctx context.Context, olderThan time.Duration) (int, error)
	Kick()
}

type Consumer interface {
	Name() string
	Queue() string
	Handle(ctx context.Context, env Envelope) error
}
