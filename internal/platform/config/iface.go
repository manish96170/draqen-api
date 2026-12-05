package config

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Subject: Domain is workflow|fields|roles|rules|blueprint; ID is Nil for fields and roles.
type Subject struct {
	Domain string
	ID     uuid.UUID
}

// Issue, Resolution, Draft, Version and Conflict are minimal shapes of 03 3.32 / section G (additive).
type Issue struct{ Path, Code, Message string }

type Resolution struct{ Path, Action string }

type Validation struct {
	OK          bool
	Pending     bool // the draft is above SyncValidateLimit and the job config.validate_draft was enqueued; the result is stored on the draft
	Errors      []Issue
	Warnings    []Issue
	Resolutions []Resolution
	Stats       map[string]int
}

type Draft struct {
	ID          uuid.UUID
	Subject     Subject
	Version     int
	BaseVersion int // additive: the config_versions.version the draft started from
	Document    json.RawMessage
	Status      string
	// ConflictToken and Conflicts are the unresolved rebase conflicts of the draft (additive): set while the draft carries them, also after a reload
	// (Open of an existing draft returns them). Resolve needs the token, so an acknowledgement of one set cannot clear a newer one.
	ConflictToken uuid.UUID
	Conflicts     []Conflict
}

// Outcome of Publish. A draft that cannot be published because its base moved or the domain rejects it is NOT an error: the call returns a Version
// with that Outcome, wrote nothing but the status of the draft, and the caller commits so the status persists. CALLERS MUST CHECK Outcome before using
// Number or ID: a nil error does not mean a version was published.
type Outcome string

const (
	OutcomePublished  Outcome = ""           // the version exists
	OutcomeConflicted Outcome = "conflicted" // the live version moved past the draft's base; the draft is now conflicted (Rebase it)
	OutcomeInvalid    Outcome = "invalid"    // the domain rejected the document (422 validation_failed); the draft is open again, Validation says why
)

type Version struct {
	ID         uuid.UUID // additive: config_versions.id
	Subject    Subject
	Number     int
	Comment    string
	Outcome    Outcome    // additive
	Validation Validation // additive: set when Outcome is OutcomeInvalid
}

type Conflict struct{ Pointer string }

type Applied struct {
	Diff        json.RawMessage // RFC 6902
	DiffSummary struct{ Added, Changed, Removed int }
	Epochs      []string
}

// Domain is implemented by 03 (workflow, fields, blueprint), 01 (roles), 06 (rules).
type Domain interface {
	Name() string
	Snapshot(ctx context.Context, q db.Querier, ws uuid.UUID, s Subject) (json.RawMessage, error)
	Validate(ctx context.Context, q db.Querier, ws uuid.UUID, s Subject, doc json.RawMessage) (Validation, error)
	// Apply runs in the publish tx and emits object-level events with origin.type=publish.
	Apply(ctx context.Context, tx db.Tx, u *events.Unit, ws uuid.UUID, s Subject, live, draft json.RawMessage) (Applied, error)
	EntitlementKey() string // draft_publish gate
}

type Engine interface {
	Open(ctx context.Context, tx db.Tx, s Subject, by uuid.UUID) (Draft, error)
	Save(ctx context.Context, tx db.Tx, id uuid.UUID, doc json.RawMessage, expectedVersion int, by uuid.UUID) (Draft, error)
	Validate(ctx context.Context, tx db.Tx, id uuid.UUID) (Validation, error)
	Publish(ctx context.Context, tx db.Tx, id uuid.UUID, comment string, by uuid.UUID) (Version, error)
	Discard(ctx context.Context, tx db.Tx, id uuid.UUID, by uuid.UUID) error
	Restore(ctx context.Context, tx db.Tx, s Subject, version int, by uuid.UUID) (Draft, error)
	Rebase(ctx context.Context, tx db.Tx, id uuid.UUID) (Draft, []Conflict, error)
	// Resolve acknowledges the conflicts a Rebase reported, named by Draft.ConflictToken (additive); see Service.Resolve.
	Resolve(ctx context.Context, tx db.Tx, id uuid.UUID, token uuid.UUID, by uuid.UUID) (Draft, error)
	// DirectPublish creates and publishes in one request (plans without draft_publish).
	DirectPublish(ctx context.Context, tx db.Tx, s Subject, doc json.RawMessage, by uuid.UUID) (Version, error)
}
