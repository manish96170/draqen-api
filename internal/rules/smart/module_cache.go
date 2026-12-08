package smart

import "sync"

// Cache is a bounded parse cache keyed by the template hash (F18 8.5: parse is cached by hash). Oldest entries go
// first. Parse errors are not cached. It is safe for concurrent use.
type Cache struct {
	mu    sync.Mutex
	max   int
	items map[string]*Template
	order []string
}

// NewCache returns a cache holding at most max templates (at least 1).
func NewCache(size int) *Cache {
	return &Cache{max: max(size, 1), items: map[string]*Template{}}
}

// Parse returns the cached template for src or parses and stores it.
func (c *Cache) Parse(src string) (*Template, error) {
	key := hashOf(src)
	c.mu.Lock()
	t, ok := c.items[key]
	c.mu.Unlock()
	if ok {
		return t, nil
	}
	t, err := Parse(src)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[key]; !ok {
		if len(c.order) >= c.max {
			delete(c.items, c.order[0])
			c.order = c.order[1:]
		}
		c.items[key], c.order = t, append(c.order, key)
	}
	return t, nil
}

// Len is the number of cached templates.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}
