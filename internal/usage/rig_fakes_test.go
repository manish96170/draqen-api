package usage

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/entitlements"
)

type fakeLimits struct {
	mu sync.Mutex
	v  map[string]entitlements.Limit
	e  error
}

func (l *fakeLimits) Limit(_ context.Context, _ uuid.UUID, key string) (entitlements.Limit, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.e != nil {
		return entitlements.Limit{}, l.e
	}
	if v, ok := l.v[key]; ok {
		return v, nil
	}
	return entitlements.Limit{Unlimited: true}, nil
}

func (l *fakeLimits) set(key string, v int64) {
	l.mu.Lock()
	l.v[key] = entitlements.Limit{Value: v}
	l.mu.Unlock()
}

type resumer struct {
	mu sync.Mutex
	n  int
}

func (r *resumer) ResumePlanLimit(context.Context, uuid.UUID) error {
	r.mu.Lock()
	r.n++
	r.mu.Unlock()
	return nil
}
