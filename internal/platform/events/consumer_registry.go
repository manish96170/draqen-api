package events

import (
	"errors"
	"sync"
)

// ErrRegistrySealed: a consumer was registered after boot sealed the registry.
var ErrRegistrySealed = errors.New("events: consumer registry is sealed")

// ConsumerRegistry holds the consumers of one process. Boot registers them, then calls Seal; later writes are refused, so the set of consumers
// cannot change while events are delivered. It is a value passed to DispatcherConfig, not package state.
type ConsumerRegistry struct {
	mu     sync.RWMutex
	sealed bool
	list   []Consumer
}

func NewConsumerRegistry() *ConsumerRegistry { return &ConsumerRegistry{} }

// Register adds a consumer. It refuses a nil consumer, an empty or duplicate name, a queue that is not in the route table, and any call after Seal.
func (r *ConsumerRegistry) Register(c Consumer) error {
	if c == nil || c.Name() == "" || !knownQueue(c.Queue()) {
		return errors.New("events: Register needs a consumer with a name and a routed queue")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sealed {
		return ErrRegistrySealed
	}
	for _, x := range r.list {
		if x.Name() == c.Name() {
			return errors.New("events: consumer registered twice: " + c.Name())
		}
	}
	r.list = append(r.list, c)
	return nil
}

// Seal ends registration; it is idempotent.
func (r *ConsumerRegistry) Seal() {
	r.mu.Lock()
	r.sealed = true
	r.mu.Unlock()
}

// For lists the consumers of a queue; it returns none before Seal (fail closed: a half-registered process delivers nothing).
func (r *ConsumerRegistry) For(queue string) (out []Consumer) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.sealed {
		return nil
	}
	for _, c := range r.list {
		if c.Queue() == queue {
			out = append(out, c)
		}
	}
	return out
}

// Sealed reports whether boot has sealed the registry.
func (r *ConsumerRegistry) Sealed() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.sealed
}
