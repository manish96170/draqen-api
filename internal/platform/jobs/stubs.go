package jobs

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const stub = "jobs: not implemented (F00-U14)"

// Enqueue inserts the jobs row in the business tx; tx.OnCommit publishes (SQS) or notifies (pg).
func Enqueue(ctx context.Context, tx db.Tx, j Job) (uuid.UUID, error) { panic(stub) }

func EnqueueKind(ctx context.Context, tx db.Tx, kind string, payload any, opts JobOpts) (uuid.UUID, error) {
	panic(stub)
}

// Register adds a job kind handler.
func Register(kind string, h Func) { panic(stub) }
