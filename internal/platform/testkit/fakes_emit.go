package testkit

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Emitter records the staged protocol of events.Unit: audit rows are written at stage time, the sync_id and the other rows at Seal.
// Steps lists the order ("audit", "stage", "sync_id", "rows"); Emit and AuditOnly after Seal return events.ErrSealed.
type Emitter struct {
	mu     sync.Mutex
	steps  []string
	staged int
	sealed bool
	id     int64
	Next   int64 // sync_id handed out by Seal; defaults to 1
	Group  uuid.UUID
	Tx     *Tx // optional: Seal marks it sealed, so idempotency.Checkpoint after Seal fails
}

func (e *Emitter) Emit(_ context.Context, ev events.Event) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sealed {
		return events.ErrSealed
	}
	if ev.Audit != nil {
		e.steps = append(e.steps, "audit")
	}
	e.steps = append(e.steps, "stage")
	e.staged++
	return nil
}

func (e *Emitter) AuditOnly(context.Context, events.AuditRow) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sealed {
		return events.ErrSealed
	}
	e.steps = append(e.steps, "audit")
	return nil
}

func (e *Emitter) Seal(context.Context) (int64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.sealed {
		e.sealed = true
		e.id = e.Next
		if e.id == 0 {
			e.id = 1
		}
		e.steps = append(e.steps, "sync_id")
		if e.Tx != nil {
			e.Tx.MarkSealed()
		}
		if e.staged > 0 {
			e.steps = append(e.steps, "rows")
		}
	}
	return e.id, nil
}

func (e *Emitter) SyncID() (int64, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.id, e.sealed
}

func (e *Emitter) ChangeGroupID() uuid.UUID { return e.Group }

func (e *Emitter) Flush(ctx context.Context) error {
	e.mu.Lock()
	need := e.staged > 0 && !e.sealed
	e.mu.Unlock()
	if !need {
		return nil
	}
	_, err := e.Seal(ctx)
	return err
}

// Steps returns a snapshot of the recorded order.
func (e *Emitter) Steps() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.steps...)
}
