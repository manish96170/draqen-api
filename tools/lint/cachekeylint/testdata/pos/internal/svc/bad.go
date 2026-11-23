package svc

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

var cache = map[string]string{}

func Put(ws uuid.UUID, id string) {
	cache["raw"] = "x"
	cache["t:"+id] = "x"
	cache[fmt.Sprintf("t:%s", id)] = "x"
	k := tenantcache.Key(uuid.Nil, "a")
	cache[k] = "x"
	k2 := tenantcache.Key(ws, "a")
	if tenantcache.IsErrorKey(k2) {
		cache[k2] = "x"
	}
}
