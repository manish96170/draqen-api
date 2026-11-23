package db

import (
	"context"
	"sync"
)

// Participating is implemented by every Tx that can host a transaction-owned participant (the events Unit): one value per key,
// created atomically, and pre-commit hooks that run before COMMIT is sent and whose error aborts the commit.
type Participating interface {
	Participant(key any, create func() any) any
	BeforeCommit(func(ctx context.Context) error)
}

// Parts is the embeddable implementation of Participating; a retry gets a fresh Tx and so a fresh Parts.
type Parts struct {
	pmu   sync.Mutex
	parts map[any]any
	pre   []func(context.Context) error
}

func (p *Parts) Participant(key any, create func() any) any {
	p.pmu.Lock()
	defer p.pmu.Unlock()
	if v, ok := p.parts[key]; ok {
		return v
	}
	if p.parts == nil {
		p.parts = map[any]any{}
	}
	v := create()
	p.parts[key] = v
	return v
}

func (p *Parts) BeforeCommit(f func(context.Context) error) {
	p.pmu.Lock()
	p.pre = append(p.pre, f)
	p.pmu.Unlock()
}

// RunBeforeCommit runs the hooks in registration order (hooks added meanwhile run too) and stops at the first error.
func (p *Parts) RunBeforeCommit(ctx context.Context) error {
	for i := 0; ; i++ {
		p.pmu.Lock()
		if i >= len(p.pre) {
			p.pmu.Unlock()
			return nil
		}
		f := p.pre[i]
		p.pmu.Unlock()
		if err := f(ctx); err != nil {
			return err
		}
	}
}
