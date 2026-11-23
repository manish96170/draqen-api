package main

import "testing"

func TestGuardAndErrorKeys(t *testing.T) {
	runCases(t, []tcase{
		{"guarded param", `func Get(k string) error { if err := tenantcache.Guard(k); err != nil { return err }; cache.Get(k); return nil }`, nil},
		{"guard assigned first", `func Get(k string) error { err := tenantcache.Guard(k); if err != nil { return err }; cache.Get(k); return nil }`, nil},
		{"guard inline", `func Get(k string) error { if tenantcache.Guard(k) != nil { return nil }; cache.Get(k); return nil }`, nil},
		{"guard result ignored", `func Get(k string) { _ = tenantcache.Guard(k); cache.Get(k) }`, []string{bad}},
		{"guard without return", `func Get(k string) { if err := tenantcache.Guard(k); err != nil { fmt.Println(err) }; cache.Get(k) }`, []string{bad}},
		{"use before guard", `func Get(k string) error { cache.Get(k); if err := tenantcache.Guard(k); err != nil { return err }; return nil }`, []string{bad}},
		{"guard of another key", `func Get(k, j string) error { if err := tenantcache.Guard(j); err != nil { return err }; cache.Get(k); return nil }`, []string{bad}},
		{"guarded then reassigned", `func Get(k string) error { if err := tenantcache.Guard(k); err != nil { return err }; k = "raw"; cache.Get(k); return nil }`, []string{bad}},
		{"unguarded param", `func Get(k string) { cache.Get(k) }`, []string{bad}},
		{"cache type unexported method", `type kc struct{ m map[string]int }
func (c *kc) peek(k string) int { return c.m[k] }`, nil},
		{"cache type exported method unguarded", `type kcache struct{ m map[string]int }
func (c *kcache) Peek(k string) int { return c.m[k] }`, []string{bad}},
		{"cache type exported method guarded", `type kcache struct{ m map[string]int }
func (c *kcache) Peek(k string) int { if tenantcache.Guard(k) != nil { return 0 }; return c.m[k] }`, nil},
		{"cache type unexported method", `type kcache struct{ m map[string]int }
func (c *kcache) peek(k string) int { return c.m[k] }`, nil},
		{"cache method call checked at caller", `type kcache struct{ m map[string]int }
func (c *kcache) peek(k string) int { return c.m[k] }
var cc kcache
func f() { cc.peek("raw") }`, []string{bad}},
	})
}

func TestErrorKeyAcceptedByMistake(t *testing.T) {
	runCases(t, []tcase{
		{"cached when IsErrorKey", `func f(ws uuid.UUID) { k := tenantcache.Key(ws, "k"); if tenantcache.IsErrorKey(k) { cache.Set(k, "v") } }`, []string{errk}},
		{"cached in else of negation", `func f(ws uuid.UUID) { k := tenantcache.Key(ws, "k"); if !tenantcache.IsErrorKey(k) { return } else { cache.Set(k, "v") } }`, []string{errk}},
		{"cached with && condition", `func f(ws uuid.UUID, c bool) { k := tenantcache.Key(ws, "k"); if c && tenantcache.IsErrorKey(k) { cache.Set(k, "v") } }`, []string{errk}},
		{"cached after non-nil Guard", `func f(ws uuid.UUID) { k := tenantcache.Key(ws, "k"); if tenantcache.Guard(k) != nil { cache.Set(k, "v") } }`, []string{errk}},
		{"cached when not error key", `func f(ws uuid.UUID) { k := tenantcache.Key(ws, "k"); if !tenantcache.IsErrorKey(k) { cache.Set(k, "v") } }`, nil},
		{"refused on error key", `func f(ws uuid.UUID) { k := tenantcache.Key(ws, "k"); if tenantcache.IsErrorKey(k) { return }; cache.Set(k, "v") }`, nil},
		{"nil workspace Key", `func f() { cache.Get(tenantcache.Key(uuid.Nil, "k")) }`, []string{errk}},
		{"nil workspace MustKey", `func f() { cache.Get(tenantcache.MustKey(uuid.Nil, "k")) }`, []string{errk}},
		{"empty kind via backquote", "func f(ws uuid.UUID) { cache.Get(tenantcache.Key(ws, ``)) }", []string{errk}},
		{"error key through variable", `func f() { k := tenantcache.Key(uuid.Nil, "k"); cache.Get(k) }`, []string{bad}},
	})
}
