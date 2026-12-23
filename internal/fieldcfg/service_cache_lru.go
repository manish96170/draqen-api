package fieldcfg

type lruEntry struct {
	key string
	e   *Effective
}

func (c *Cache) get(key string) *Effective {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.byKey[key]; ok {
		c.lru.MoveToFront(el)
		return el.Value.(*lruEntry).e
	}
	return nil
}

func (c *Cache) put(key string, e *Effective) *Effective {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.byKey[key]; ok {
		c.lru.MoveToFront(el)
		return el.Value.(*lruEntry).e
	}
	c.byKey[key] = c.lru.PushFront(&lruEntry{key: key, e: e})
	for c.lru.Len() > LRUSize {
		last := c.lru.Back()
		c.lru.Remove(last)
		delete(c.byKey, last.Value.(*lruEntry).key)
	}
	return e
}
