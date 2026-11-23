package svc

import (
	"fmt"

	"example.test/m/internal/platform/tenantcache"
	"github.com/google/uuid"
)

type memCache struct{ m map[string]string }

func (c *memCache) get(k string) string { return c.m[k] }

func (c *memCache) Get(k string) string {
	if err := tenantcache.Guard(k); err != nil {
		return ""
	}
	return c.get(k)
}

var cache = &memCache{}

func Literal() string { return cache.Get("t:ws:x") }

func Formatted(ws uuid.UUID) string { return cache.Get(fmt.Sprintf("t:%s:x", ws)) }

func ErrorKey() string { return cache.Get(tenantcache.Key(uuid.Nil, "x")) }

func Mistake(ws uuid.UUID) {
	k := tenantcache.Key(ws, "x")
	if tenantcache.IsErrorKey(k) {
		_ = cache.Get(k)
	}
}
