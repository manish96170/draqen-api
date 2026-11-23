package svc

import (
	"example.test/m/internal/platform/tenantcache"
	"github.com/google/uuid"
)

type memCache struct{ m map[string]string }

func (c *memCache) Get(k string) string {
	if err := tenantcache.Guard(k); err != nil {
		return ""
	}
	return c.m[k]
}

var cache = &memCache{}

func key(ws uuid.UUID, id string) string { return tenantcache.Key(ws, "item", id) }

func Direct(ws uuid.UUID) string { return cache.Get(tenantcache.MustKey(ws, "x")) }

func ViaHelper(ws uuid.UUID, id string) string { return cache.Get(key(ws, id)) }

func Held(ws uuid.UUID) string {
	k := tenantcache.Key(ws, "x")
	if tenantcache.IsErrorKey(k) {
		return ""
	}
	return cache.Get(k)
}
