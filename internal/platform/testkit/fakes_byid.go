package testkit

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

var _ queue.ByIDRunner = (*ByIDRunner)(nil)

// ByIDRunner is an in-memory queue.ByIDRunner (the claim-by-id path of the SQS jobs pointer runner). Rows maps a job id to the Delivery its claim
// would produce; an id that is not in Rows is an unknown job (acked, nothing runs, like the real claim). The handler runs once per call; Calls lists
// the ids it was asked for, Ran those that reached the handler.
type ByIDRunner struct {
	mu    sync.Mutex
	Rows  map[uuid.UUID]queue.Delivery
	Calls []uuid.UUID
	Ran   []uuid.UUID
}

func (r *ByIDRunner) RunByID(ctx context.Context, id uuid.UUID, h queue.Handler) error {
	r.mu.Lock()
	r.Calls = append(r.Calls, id)
	d, ok := r.Rows[id]
	if ok {
		r.Ran = append(r.Ran, id)
	}
	r.mu.Unlock()
	if !ok {
		return nil
	}
	return h(ctx, d)
}
