package translation

import (
	"fmt"
	"sort"
	"sync"
)

// Loaders is the ContentLoader registry (F24 8.1). Owners register once at start up; lookups are concurrent.
type Loaders struct {
	mu sync.RWMutex
	by map[string]ContentLoader
}

func NewLoaders() *Loaders { return &Loaders{by: map[string]ContentLoader{}} }

// Register adds l under l.Kind(). An empty kind, a nil loader or a second loader for one kind is an error.
func (r *Loaders) Register(l ContentLoader) error {
	if l == nil || l.Kind() == "" {
		return fmt.Errorf("%w: loader without a kind", ErrBadInput)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.by[l.Kind()]; dup {
		return fmt.Errorf("%w: loader %q registered twice", ErrBadInput, l.Kind())
	}
	r.by[l.Kind()] = l
	return nil
}

// Get returns the loader of kind or ErrNoLoader.
func (r *Loaders) Get(kind string) (ContentLoader, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if l, ok := r.by[kind]; ok {
		return l, nil
	}
	return nil, ErrNoLoader
}

// Kinds lists the registered kinds in order.
func (r *Loaders) Kinds() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.by))
	for k := range r.by {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
