package jobs

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type Job struct {
	Kind        string
	Workspace   uuid.UUID
	Payload     any
	RunAt       time.Time
	Queue       string // default from job_kinds
	GroupKey    string
	DedupeKey   string
	Priority    int
	RequestedBy uuid.UUID
}

// JobOpts is the F10/F13/F15-style option set of EnqueueKind.
type JobOpts struct {
	DedupeKey string
	Delay     time.Duration
	GroupKey  string
	Priority  int
}

type Run struct {
	ID        uuid.UUID
	Kind      string
	Workspace uuid.UUID
	Payload   json.RawMessage
	Attempt   int
	Progress  func(done, total int)
	Heartbeat func()
}

type Func func(ctx context.Context, j Run) error

// Registry is what bootstrap.App exposes (additive to the doc: App names the type jobs.Registry).
type Registry interface {
	Register(kind string, h Func)
}
