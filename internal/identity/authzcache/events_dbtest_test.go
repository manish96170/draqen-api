//go:build dbtest

package authzcache_test

import (
	"sync"

	"github.com/manish96170/draqen-api/internal/identity/authzcache"
)

type events struct {
	mu sync.Mutex
	n  map[string]int
}

func (e *events) Observe(ev authzcache.Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.n == nil {
		e.n = map[string]int{}
	}
	e.n[ev.Kind+"/"+ev.Op]++
}

func (e *events) get(kind, op string) int { e.mu.Lock(); defer e.mu.Unlock(); return e.n[kind+"/"+op] }
