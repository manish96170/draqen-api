//go:build dbtest

package eventqueue_test

import (
	"context"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// probe is a consumer that records what it handled and can fail.
type probe struct {
	name string
	mu   sync.Mutex
	seen map[string]int
	envs []events.Envelope
	fail error
}

func (p *probe) Name() string  { return p.name }
func (p *probe) Queue() string { return "events-rules" }
func (p *probe) Handle(_ context.Context, env events.Envelope) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail != nil {
		return p.fail
	}
	if p.seen == nil {
		p.seen = map[string]int{}
	}
	p.seen[env.ID.String()]++
	p.envs = append(p.envs, env)
	return nil
}

// sealed is a registry fixed at "boot" with the given consumers.
func sealed(t testing.TB, cs ...events.Consumer) *events.ConsumerRegistry {
	t.Helper()
	r := events.NewConsumerRegistry()
	for _, c := range cs {
		if err := r.Register(c); err != nil {
			t.Fatal(err)
		}
	}
	r.Seal()
	return r
}
