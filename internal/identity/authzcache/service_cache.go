package authzcache

import (
	"container/list"
	"sync"
	"time"

	"github.com/google/uuid"
)

type wsKey struct {
	ws    uuid.UUID
	roles int64
}

type actorKey struct {
	ws, user       uuid.UUID
	roles, subject int64
}

type entry[K comparable, V any] struct {
	k        K
	ws, user uuid.UUID
	v        V
	exp      time.Time
}

// lru is a bounded, expiring map. gen counts drops: a load that began before a drop must not publish (put refuses a stale generation).
type lru[K comparable, V any] struct {
	mu  sync.Mutex
	max int
	ll  *list.List
	m   map[K]*list.Element
	gen uint64
}

func newLRU[K comparable, V any](max int) *lru[K, V] {
	return &lru[K, V]{max: max, ll: list.New(), m: map[K]*list.Element{}}
}

func (c *lru[K, V]) generation() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

func (c *lru[K, V]) get(k K, now time.Time) (v V, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, found := c.m[k]
	if !found {
		return v, false
	}
	e := el.Value.(*entry[K, V])
	if !now.Before(e.exp) {
		c.remove(el)
		return v, false
	}
	c.ll.MoveToFront(el)
	return e.v, true
}

// put stores v unless a drop happened since gen was read; it returns how many entries the size bound evicted.
func (c *lru[K, V]) put(gen uint64, k K, ws, user uuid.UUID, v V, exp time.Time) (evicted int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return 0
	}
	if el, ok := c.m[k]; ok {
		c.remove(el)
	}
	c.m[k] = c.ll.PushFront(&entry[K, V]{k, ws, user, v, exp})
	for c.ll.Len() > c.max {
		c.remove(c.ll.Back())
		evicted++
	}
	return evicted
}

func (c *lru[K, V]) remove(el *list.Element) {
	delete(c.m, c.ll.Remove(el).(*entry[K, V]).k)
}

// drop removes the entries of ws (of one user when user is not nil) and invalidates loads in flight.
func (c *lru[K, V]) drop(ws, user uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	for el := c.ll.Front(); el != nil; {
		next := el.Next()
		if e := el.Value.(*entry[K, V]); e.ws == ws && (user == uuid.Nil || e.user == user) {
			c.remove(el)
		}
		el = next
	}
}

func (c *lru[K, V]) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len()
}
