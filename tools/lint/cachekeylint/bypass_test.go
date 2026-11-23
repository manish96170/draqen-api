package main

import "testing"

// Each case is one bypass found in the review (B01..B08, M03) plus the neighbouring form that must stay clean.
func TestStorageNotNames(t *testing.T) {
	runCases(t, []tcase{
		{"B01 unnamed map store", "var store = map[string]string{}\nfunc F(id string) { store[id] = \"x\" }\n", []string{"2:key-origin"}},
		{"B01 map named memo", "var memo = map[string]string{}\nfunc F(id string) { memo[id] = \"x\" }\n", []string{"2:key-origin"}},
		{"B01 map named lookup", "var lookup = map[string]string{}\nfunc F(id string) { lookup[id] = \"x\" }\n", []string{"2:key-origin"}},
		{"B01 literal key into a mutated map", "var lookup = map[string]string{}\nfunc F() { lookup[\"raw\"] = \"x\" }\n", []string{"2:key-not-tenantcache"}},
		{"B01 sync.Map", "var store sync.Map\nfunc F(id string) { store.Store(id, \"x\") }\n", []string{"2:key-origin"}},
		{"B01 cache named map with a safe key", "var cache = map[string]string{}\nfunc F(k string) {\n\tif tenantcache.Guard(k) != nil {\n\t\treturn\n\t}\n\tcache[k] = \"x\"\n}\nfunc G(ws uuid.UUID) { F(tenantcache.Key(ws, \"a\")) }\n", nil},
		{"B01 promoted method", "type Cache struct{}\nfunc (*Cache) Set(k, v string) {}\ntype holder struct{ *Cache }\nfunc F(h *holder, id string) { h.Set(id, \"x\") }\n", []string{"4:key-origin"}},
		{"B01 generic cache", "type Cache[T any] struct{}\nfunc (*Cache[T]) Set(k string, v T) {}\nfunc F(c *Cache[string], id string) { c.Set(\"raw\", id) }\n", []string{"3:key-not-tenantcache"}},
		{"B01 method value", "type Cache struct{}\nfunc (*Cache) Set(k, v string) {}\nfunc F(c *Cache, id string) { put := c.Set; put(id, \"x\") }\n", []string{"3:cache-method-value"}},
		{"B01 type with a cache name but no write verb is not a cache", "type CacheControl struct{}\nfunc (*CacheControl) Get(n string) string { return n }\nfunc F(c *CacheControl) { _ = c.Get(\"max-age\") }\n", nil},
		{"read-only table is a lookup", "var table = map[string]int{\"a\": 1}\nfunc F(n string) int { return table[n] }\n", nil},
		{"table filled only from init", "var table = map[string]int{}\nfunc init() { table[\"a\"] = 1 }\nfunc F(n string) int { return table[n] }\n", nil},
		{"table filled from a function only init calls", "var table = map[string]int{}\nfunc reg(n string) { table[n] = 1 }\nfunc init() { reg(\"a\") }\nfunc F(n string) int { return table[n] }\n", nil},
		{"table filled from a closure is runtime", "var table = map[string]int{}\nfunc init() { go func() { table[\"a\"] = 1 }() }\nfunc F(n string) int { return table[n] }\n", []string{"2:key-not-tenantcache", "3:key-origin"}},
	})
}

func TestRefusalDominates(t *testing.T) {
	const pre = "var cache = map[string]string{}\n"
	runCases(t, []tcase{
		{"B02 dynamic kind", pre + "func F(ws uuid.UUID, kind string) { cache[tenantcache.Key(ws, kind)] = \"x\" }\n", []string{"2:key-unrefused"}},
		{"B02 constant kind still needs a refusal", pre + "func F(ws uuid.UUID) { cache[tenantcache.Key(ws, \"a\")] = \"x\" }\n", []string{"2:key-unrefused"}},
		{"B02 nil workspace", pre + "func F() { cache[tenantcache.Key(uuid.Nil, \"a\")] = \"x\" }\n", []string{"2:error-key"}},
		{"B02 empty kind", pre + "func F(ws uuid.UUID) { cache[tenantcache.Key(ws, \"\")] = \"x\" }\n", []string{"2:error-key"}},
		{"B02 MustKey cannot be an error key", pre + "func F(ws uuid.UUID, kind string) { cache[tenantcache.MustKey(ws, kind)] = \"x\" }\n", nil},
		{"B02 guard under a condition does not dominate", pre + "func F(ws uuid.UUID, kind string, flag bool) {\n\tk := tenantcache.Key(ws, kind)\n\tif flag {\n\t\tif tenantcache.Guard(k) != nil {\n\t\t\treturn\n\t\t}\n\t}\n\tcache[k] = \"x\"\n}\n", []string{"9:key-unrefused"}},
		{"B02 guard before the access", pre + "func F(ws uuid.UUID, kind string) {\n\tk := tenantcache.Key(ws, kind)\n\tif tenantcache.Guard(k) != nil {\n\t\treturn\n\t}\n\tcache[k] = \"x\"\n}\n", nil},
		{"B02 guard through an error variable", pre + "func F(ws uuid.UUID, kind string) {\n\tk := tenantcache.Key(ws, kind)\n\terr := tenantcache.Guard(k)\n\tif err != nil {\n\t\treturn\n\t}\n\tcache[k] = \"x\"\n}\n", nil},
		{"B02 guard in the if init", pre + "func F(ws uuid.UUID, kind string) {\n\tk := tenantcache.Key(ws, kind)\n\tif err := tenantcache.Guard(k); err != nil {\n\t\treturn\n\t}\n\tcache[k] = \"x\"\n}\n", nil},
		{"B02 IsErrorKey early return", pre + "func F(ws uuid.UUID, kind string) {\n\tk := tenantcache.Key(ws, kind)\n\tif tenantcache.IsErrorKey(k) {\n\t\treturn\n\t}\n\tcache[k] = \"x\"\n}\n", nil},
		{"B02 access inside the success branch", pre + "func F(ws uuid.UUID, kind string) {\n\tk := tenantcache.Key(ws, kind)\n\tif !tenantcache.IsErrorKey(k) {\n\t\tcache[k] = \"x\"\n\t}\n}\n", nil},
		{"B02 access in the error branch", pre + "func F(ws uuid.UUID, kind string) {\n\tk := tenantcache.Key(ws, kind)\n\tif tenantcache.IsErrorKey(k) {\n\t\tcache[k] = \"x\"\n\t}\n}\n", []string{"5:error-key"}},
		{"B02 guard that only logs does not refuse", pre + "func F(ws uuid.UUID, kind string) {\n\tk := tenantcache.Key(ws, kind)\n\tif tenantcache.Guard(k) != nil {\n\t\tfmt.Println(k)\n\t}\n\tcache[k] = \"x\"\n}\n", []string{"7:key-unrefused"}},
		{"B02 key reassigned after the guard", pre + "func F(ws uuid.UUID, kind string, raw string) {\n\tk := tenantcache.Key(ws, kind)\n\tif tenantcache.Guard(k) != nil {\n\t\treturn\n\t}\n\tk = raw\n\tcache[k] = \"x\"\n}\n", []string{"8:key-unrefused"}},
		{"B02 key reassigned in a loop after the guard", pre + "func F(ws uuid.UUID, kind string, raws []string) {\n\tk := tenantcache.Key(ws, kind)\n\tif tenantcache.Guard(k) != nil {\n\t\treturn\n\t}\n\tfor _, r := range raws {\n\t\tcache[k] = \"x\"\n\t\tk = r\n\t}\n}\n", []string{"8:key-unrefused"}},
		{"M03 a receive in the guard body does not panic", pre + "func F(ws uuid.UUID, kind string, ch chan int) {\n\tk := tenantcache.Key(ws, kind)\n\tif tenantcache.Guard(k) != nil {\n\t\t<-ch\n\t}\n\tcache[k] = \"x\"\n}\n", []string{"7:key-unrefused"}},
		{"M03 a receive then return still refuses", pre + "func F(ws uuid.UUID, kind string, ch chan int) {\n\tk := tenantcache.Key(ws, kind)\n\tif tenantcache.Guard(k) != nil {\n\t\t<-ch\n\t\treturn\n\t}\n\tcache[k] = \"x\"\n}\n", nil},
	})
}

func TestProvenanceIsNotAGuard(t *testing.T) {
	const pre = "var cache = map[string]string{}\nfunc F(k string) {\n\tif tenantcache.Guard(k) != nil {\n\t\treturn\n\t}\n\tcache[k] = \"x\"\n}\n"
	runCases(t, []tcase{
		{"B03 a marker guard does not prove the origin", pre + "func G() { F(\"raw\") }\n", []string{"6:key-origin"}},
		{"B03 raw parameter caller", pre + "func G(id string) { F(id) }\n", []string{"6:key-origin"}},
		{"B03 every caller builds a tenantcache key", pre + "func G(ws uuid.UUID) { F(tenantcache.Key(ws, \"a\")) }\n", nil},
		{"B03 one bad caller is enough", pre + "func G(ws uuid.UUID) { F(tenantcache.Key(ws, \"a\")) }\nfunc H(id string) { F(id) }\n", []string{"6:key-origin"}},
		{"B03 function with no caller proves nothing", pre, []string{"6:key-origin"}},
		{"B03 function used as a value proves nothing", pre + "var f = F\nfunc G(ws uuid.UUID) { F(tenantcache.Key(ws, \"a\")) }\n", []string{"6:key-origin"}},
		{"B03 unguarded parameter needs a safe argument", "var cache = map[string]string{}\nfunc put(k string) { cache[k] = \"x\" }\nfunc G(ws uuid.UUID) { put(tenantcache.MustKey(ws, \"a\")) }\n", nil},
		{"B03 unguarded parameter with an unrefused argument", "var cache = map[string]string{}\nfunc put(k string) { cache[k] = \"x\" }\nfunc G(ws uuid.UUID, kind string) { put(tenantcache.Key(ws, kind)) }\n", []string{"2:key-origin"}},
		{"callee guard and an error check refuse in the caller", "var cache = map[string]string{}\nfunc get(k string) (string, error) {\n\tif err := tenantcache.Guard(k); err != nil {\n\t\treturn \"\", err\n\t}\n\treturn cache[k], nil\n}\nfunc touch(k string) { cache[k] = \"x\" }\nfunc G(ws uuid.UUID, kind string) error {\n\tk := tenantcache.Key(ws, kind)\n\tif _, err := get(k); err != nil {\n\t\treturn err\n\t}\n\ttouch(k)\n\treturn nil\n}\n", nil},
	})
}

func TestRangeAndTypes(t *testing.T) {
	const pre = "var cache = map[string]string{}\nfunc init() {}\nfunc W(ws uuid.UUID) { k := tenantcache.MustKey(ws, \"a\"); cache[k] = \"x\" }\n"
	runCases(t, []tcase{
		{"B06 range value is not a key", pre + "func F() {\n\tfor _, v := range cache {\n\t\tcache[v] = \"x\"\n\t}\n}\n", []string{"6:key-not-tenantcache"}},
		{"B06 range key of the cache is", pre + "func F() {\n\tfor k := range cache {\n\t\tdelete(cache, k)\n\t}\n}\n", nil},
		{"B06 range key of a plain slice is not", pre + "func F(raws []string) {\n\tfor _, k := range raws {\n\t\tdelete(cache, k)\n\t}\n}\n", []string{"6:key-not-tenantcache"}},
		{"B08 struct key without the workspace", "type Key struct{ ID string }\nvar cache = map[Key]string{}\nfunc F(id string) { cache[Key{ID: id}] = \"x\" }\n", []string{"3:key-not-string"}},
		{"B08 int key", "var cache = map[int]string{}\nfunc F(id int) { cache[id] = \"x\" }\n", []string{"2:key-not-string"}},
		{"B08 key led by the workspace uuid is the typed contract", "type Key struct {\n\tWS uuid.UUID\n\tID string\n}\nvar cache = map[Key]string{}\nfunc F(ws uuid.UUID, id string) { cache[Key{WS: ws, ID: id}] = \"x\" }\n", nil},
	})
}
