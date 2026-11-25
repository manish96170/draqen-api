package testkit

import (
	"context"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

var (
	_ events.Publisher      = (*Publisher)(nil)
	_ events.ModePublisher  = (*Publisher)(nil)
	_ events.EgressConsumer = (*EgressHook)(nil)
)

// EgressHook is a consumer that sends content out: it applies Policy, so a test can check that the dispatcher withholds what AllowEgress refuses.
type EgressHook struct {
	Name_  string
	Queue_ string
	Policy events.EgressPolicy
	Got    []events.Envelope
}

func (h *EgressHook) Name() string  { return h.Name_ }
func (h *EgressHook) Queue() string { return h.Queue_ }
func (h *EgressHook) Handle(_ context.Context, e events.Envelope) error {
	h.Got = append(h.Got, e)
	return nil
}
func (h *EgressHook) EgressPolicy(context.Context, events.Envelope) (events.EgressPolicy, error) {
	return h.Policy, nil
}

// DeliveryMode: the fake records in memory, no network send can be overtaken.
func (*Publisher) DeliveryMode() string { return events.ModeAtomic }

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
