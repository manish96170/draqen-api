package svc

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

var cache = map[string]string{}

func Put(ws uuid.UUID, kind string) {
	k := tenantcache.Key(ws, kind)
	if err := tenantcache.Guard(k); err != nil {
		return
	}
	cache[k] = "x"
	cache[tenantcache.MustKey(ws, "b", "p")] = "y"
}

func Get(ws uuid.UUID, kind string) string {
	k := tenantcache.Key(ws, kind)
	if tenantcache.IsErrorKey(k) {
		return ""
	}
	return cache[k]
}
