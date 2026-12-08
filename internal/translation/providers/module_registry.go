package providers

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// Registry errors.
var (
	ErrBadName   = errors.New("providers: invalid provider name")
	ErrDuplicate = errors.New("providers: duplicate provider name")
	ErrBadEntry  = errors.New("providers: invalid provider entry")
	ErrNotFound  = errors.New("providers: provider not found")
)

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// Provider is a registered translator with its breaker.
type Provider struct {
	Name     string
	Priority int
	Kind     Kind
	Caps     Caps
	T        Translator
	Breaker  *Breaker
	seq      int
}

// Local reports whether the provider is internal (may receive text when external providers are not allowed).
func (p Provider) Local() bool { return p.Caps.LocalOnly }

// Registry holds named providers in a deterministic order: priority ascending, then registration order.
// It is safe for concurrent use; List returns a snapshot.
type Registry struct {
	clk clock.Clock
	cfg BreakerConfig

	mu  sync.RWMutex
	by  map[string]Provider
	seq int
}

// NewRegistry returns an empty registry whose providers get a breaker with cfg timed by clk.
func NewRegistry(clk clock.Clock, cfg BreakerConfig) *Registry {
	return &Registry{clk: clk, cfg: cfg, by: map[string]Provider{}}
}

// Register validates and adds a provider. Capabilities are read once, at registration.
func (r *Registry) Register(name string, priority int, t Translator) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("%w: %q", ErrBadName, name)
	}
	if t == nil || priority < 0 {
		return fmt.Errorf("%w: %s", ErrBadEntry, name)
	}
	k, caps := t.Kind(), t.Caps()
	if !k.Valid() || caps.MaxCharsPerReq <= 0 || caps.MaxSegsPerReq <= 0 {
		return fmt.Errorf("%w: %s", ErrBadEntry, name)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.by[name]; ok {
		return fmt.Errorf("%w: %s", ErrDuplicate, name)
	}
	r.seq++
	r.by[name] = Provider{Name: name, Priority: priority, Kind: k, Caps: caps, T: t, Breaker: NewBreaker(r.clk, r.cfg), seq: r.seq}
	return nil
}

// Remove deletes a provider; its breaker state goes with it.
func (r *Registry) Remove(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.by[name]; !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	delete(r.by, name)
	return nil
}

// Get returns one provider by name.
func (r *Registry) Get(name string) (Provider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.by[name]
	return p, ok
}

// List returns the providers in chain order.
func (r *Registry) List() []Provider {
	r.mu.RLock()
	out := make([]Provider, 0, len(r.by))
	for _, p := range r.by {
		out = append(out, p)
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].seq < out[j].seq
	})
	return out
}
