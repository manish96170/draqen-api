package main

import "testing"

func TestOtherCacheShapes(t *testing.T) {
	runCases(t, []tcase{
		{"method value alias", `func f() { g := cache.Get; g("raw") }`, []string{bad}},
		{"method value alias good", `func f(ws uuid.UUID) { g := cache.Get; g(tenantcache.Key(ws, "k")) }`, nil},
		{"cache by package path", "package svc\nimport \"github.com/x/ristretto\"\nfunc f(store *ristretto.Store) { store.Get(\"raw\") }\n", []string{bad}},
		{"seeded map literal", `var warmCache = map[string]int{"t:x": 1}`, []string{bad}},
		{"seeded map literal assignment", `func f() { warmCache := map[string]int{"t:x": 1}; _ = warmCache }`, []string{bad}},
		{"seeded with Key", `func f(ws uuid.UUID) { warmCache := map[string]int{tenantcache.Key(ws, "k"): 1}; _ = warmCache }`, nil},
		{"cache-named free function literal", `func f() { lookupCache("raw") }`, []string{bad}},
		{"cache-named method literal", `func f(s S) { s.getFromCache("raw") }`, []string{bad}},
		{"cache-named function with uuid", `func f(ws uuid.UUID) { invalidateCache(ws) }`, nil},
		{"cache-named function with constant", "const k = \"t:x\"\nfunc f() { lookupCache(k) }", []string{bad}},
		{"constructor is not a sink", `func f() { _ = newCache(1024) }`, nil},
		{"named result", `func f() (k string) { cache.Get(k); return }`, []string{bad}},
		{"reassigned inside closure", `func f(ws uuid.UUID) { k := tenantcache.Key(ws, "k"); func() { k = "raw" }(); cache.Get(k) }`, []string{bad}},
		{"type assertion key", `func f(v any) { cache.Get(v.(string)) }`, []string{bad}},
		{"lowercased key", `func f(ws uuid.UUID) { cache.Get(strings.ToLower(tenantcache.Key(ws, "k"))) }`, []string{bad}},
		{"index of struct field cache", `func f(s S) { _ = s.userCache["raw"] }`, []string{bad}},
		{"nested field cache", `func f(s S) { s.deps.Cache.Set("raw", "v") }`, []string{bad}},
		{"cache passed to helper", `func help(c *Cache, k string) { c.Get(k) }
func f() { help(cache, "raw") }`, []string{bad}},
	})
}
