package releases_test

import (
	"context"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// rec records the staged events.
type rec struct {
	mu     sync.Mutex
	Evs    []events.Event
	Audits []string
}

func (r *rec) Emit(_ context.Context, _ db.Tx, ev events.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Evs = append(r.Evs, ev)
	return nil
}

func (r *rec) AuditOnly(_ context.Context, _ db.Tx, a events.AuditRow) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Audits = append(r.Audits, a.Action)
	return nil
}

func (r *rec) types() []string {
	var out []string
	for _, e := range r.Evs {
		out = append(out, e.Type)
	}
	return out
}
