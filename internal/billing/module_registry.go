package billing

import (
	"fmt"
	"sort"
	"sync"
)

// Registry holds the providers by name. Boot code builds one, calls Register per adapter and Select with instance_config billing.provider.
// There is no package-level registry: tenantctxlint rejects package-level writes outside init.
// Selection by name fails closed: no default, no fallback.
type Registry struct {
	mu sync.RWMutex
	m  map[string]Provider
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{m: map[string]Provider{}} }

// Register adds p under p.Name(). A nil provider, an empty name or a second provider of the same name is an error.
func (r *Registry) Register(p Provider) error {
	if p == nil {
		return fmt.Errorf("%w: nil provider", ErrInvalidInput)
	}
	name := p.Name()
	if name == "" {
		return fmt.Errorf("%w: empty provider name", ErrInvalidInput)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.m[name]; dup {
		return fmt.Errorf("%w: provider %q already registered", ErrInvalidInput, name)
	}
	r.m[name] = p
	return nil
}

// Select returns the provider registered under exactly name, the value of instance_config billing.provider.
func (r *Registry) Select(name string) (Provider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.m[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownProvider, name)
	}
	return p, nil
}

// Names lists the registered names, sorted.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.m))
	for n := range r.m {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
