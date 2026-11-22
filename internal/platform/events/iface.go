package events

import (
	"context"
	"encoding/json"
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
	IdempotencyKey string
	OccurredAt     time.Time // zero -> clock.From(ctx).Now()
	Issue          *IssueEventRow
	Audit          *AuditRow
	Change         *ChangeSpec
}

// UnitOpts: Bulk allocates one sync_id per chunk; Workspace defaults to the actor's.
type UnitOpts struct {
	Workspace     uuid.UUID
	Bulk          bool
	ChangeGroupID uuid.UUID
}

// Unit is the emission unit of one transaction (opaque).
type Unit struct{ _ struct{} }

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
