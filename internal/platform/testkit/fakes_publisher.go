package testkit

import (
	"context"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

var _ events.Publisher = (*Publisher)(nil)

// Publisher records the relay's messages in order; Err, when set, fails every Publish without recording (F00-U13).
type Publisher struct {
	mu   sync.Mutex
	Err  error
	Sent []events.Dispatch
}

func (p *Publisher) Publish(_ context.Context, msgs ...events.Dispatch) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Err != nil {
		return p.Err
	}
	p.Sent = append(p.Sent, msgs...)
	return nil
}
