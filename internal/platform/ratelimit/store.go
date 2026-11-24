package ratelimit

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// KindAggregate is the subject kind of the workspace aggregate bucket (R2-X6, 06 13.8). Additive constant; SubjectKind is unchanged.
const KindAggregate SubjectKind = "workspace_aggregate"

// BucketKey names one persisted leaky bucket (06 13.8: subject_kind, subject_id, dimension). Workspace is part of the key here so a
// bucket of one workspace is never the bucket of another (open question: the DDL primary key has no workspace_id).
type BucketKey struct {
	Workspace uuid.UUID
	Kind      SubjectKind
	ID, Dim   string
}

// Delta is the cost one instance added to a bucket since its last flush (negative for a refund).
type Delta struct {
	Key      BucketKey
	Cost     float64
	Capacity float64
}

// Merged is the level the store holds after merging, at the store's own time At.
type Merged struct {
	Key   BucketKey
	Level float64
	At    time.Time
}

// UsageRow is one api_usage_hourly increment (06 13.10).
type UsageRow struct {
	Workspace         uuid.UUID
	Hour              time.Time
	CredKind          string
	CredID, UserID    uuid.UUID
	Endpoint          string
	Requests, Cost    int64
	MaxCost           int64
	Throttled, Errors int64
}

// Store is the persisted side (the draqen_system pool adapter of U81's tables). Merge applies level = max(0, level - leak x dt) + cost per
// delta and returns every merged level; it must return one Merged per Delta or an error. The request path never calls it.
type Store interface {
	Merge(ctx context.Context, deltas []Delta) ([]Merged, error)
	AddUsage(ctx context.Context, rows []UsageRow) error
}
