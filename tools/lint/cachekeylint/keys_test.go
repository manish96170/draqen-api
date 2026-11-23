package main

import "testing"

const bad, errk = "key-not-tenantcache", "error-key"

func TestKeyForms(t *testing.T) {
	runCases(t, []tcase{
		{"good Key", `func f(ws uuid.UUID) { cache.Get(tenantcache.Key(ws, "k", "p")) }`, nil},
		{"good MustKey", `func f(ws uuid.UUID) { cache.Set(tenantcache.MustKey(ws, "k"), "v") }`, nil},
		{"literal", `func f() { cache.Get("t:abc:x") }`, []string{bad}},
		{"constant folding", `const k = "t:" + "abc"
func f() { cache.Get(k) }`, []string{bad}},
		{"split string", `func f(ws string) { cache.Get("t:" + ws + ":x") }`, []string{bad}},
		{"concat with Key", `func f(ws uuid.UUID) { cache.Get(tenantcache.Key(ws, "k") + ":x") }`, []string{bad}},
		{"Sprintf t: key", `func f(ws uuid.UUID) { cache.Get(fmt.Sprintf("t:%s:k", ws)) }`, []string{bad}},
		{"struct field key", `type S struct{ key string }
func f(s S) { cache.Get(s.key) }`, []string{bad}},
		{"map cache index", `func f() { _ = userCache["x"] }`, []string{bad}},
		{"map cache write", `func f(k string) { userCache[k] = "v" }`, []string{bad}},
		{"delete builtin", `func f(k string) { delete(userCache, k) }`, []string{bad}},
		{"non-keyed method obvious string", `func f() { cache.Warm("t:x") }`, []string{bad}},
		{"context first arg", `func f(ctx context.Context) { cache.Set(ctx, "raw", "v") }`, []string{bad}},
		{"context first arg good", `func f(ctx context.Context, ws uuid.UUID) { cache.Set(ctx, tenantcache.Key(ws, "k"), "v") }`, nil},
		{"typed cache by constructor", `func f() { c2 := &LruCache{}; c2.Get("x") }`, []string{bad}},
		{"typed cache by declared type", `func f(store *RedisCache) { store.Get("x") }`, []string{bad}},
		{"string conversion of Key", `func f(ws uuid.UUID) { cache.Get(string(tenantcache.Key(ws, "k"))) }`, nil},
		{"string conversion of literal", `func f() { cache.Get(string("x")) }`, []string{bad}},
		{"struct key is not a string key", `type wk struct{ ws uuid.UUID }
func f(ws uuid.UUID) { _ = userCache[wk{ws}]; var k uuid.UUID; delete(userCache, k) }`, nil},
	})
}

func TestImportForms(t *testing.T) {
	tcImp := `import tcx "example.test/m/internal/platform/tenantcache"`
	dot := `import . "example.test/m/internal/platform/tenantcache"`
	uu := `import "github.com/google/uuid"`
	runCases(t, []tcase{
		{"alias good", "package svc\n" + tcImp + "\nvar cache C\nfunc f(ws W) { cache.Get(tcx.Key(ws, \"k\")) }", nil},
		{"alias nil workspace", "package svc\n" + uu + "\n" + tcImp + "\nvar cache C\nfunc f() { cache.Get(tcx.Key(uuid.Nil, \"k\")) }", []string{errk}},
		{"dot good", "package svc\n" + dot + "\nvar cache C\nfunc f(ws W) { cache.Get(Key(ws, \"k\")) }", nil},
		{"dot nil workspace", "package svc\nimport . \"github.com/google/uuid\"\n" + dot + "\nvar cache C\nfunc f() { cache.Get(MustKey(Nil, \"k\")) }", []string{errk}},
		{"empty kind", "package svc\n" + tcImp + "\nvar cache C\nfunc f(ws W) { cache.Get(tcx.Key(ws, \"\")) }", []string{errk}},
		{"shadowed package name", "package svc\n" + tcImp + "\nvar cache C\nfunc f(ws W) { tcx := fake{}; cache.Get(tcx.Key(ws, \"k\")) }", []string{bad}},
		{"shadowed Key func", "package svc\n" + dot + "\nvar cache C\nfunc f(ws W) { Key := func(W, string) string { return \"x\" }; cache.Get(Key(ws, \"k\")) }", []string{bad}},
		{"other package Key", "package svc\nimport fake \"example.test/m/fake\"\nvar cache C\nfunc f(ws W) { cache.Get(fake.Key(ws, \"k\")) }", []string{bad}},
		{"blank import is not a key builder", "package svc\nimport _ \"example.test/m/internal/platform/tenantcache\"\nvar cache C\nfunc f() { cache.Get(Key(w, \"k\")) }", []string{bad}},
	})
}

func TestKeyHeldInVariable(t *testing.T) {
	runCases(t, []tcase{
		{"variable from Key", `func f(ws uuid.UUID) { k := tenantcache.Key(ws, "k"); cache.Get(k) }`, nil},
		{"var decl from Key", `func f(ws uuid.UUID) { var k = tenantcache.Key(ws, "k"); cache.Get(k) }`, nil},
		{"variable from literal", `func f() { k := "t:x"; cache.Get(k) }`, []string{bad}},
		{"reassigned to literal", `func f(ws uuid.UUID) { k := tenantcache.Key(ws, "k"); k = "raw"; cache.Get(k) }`, []string{bad}},
		{"modified in place", `func f(ws uuid.UUID) { k := tenantcache.Key(ws, "k"); k += ":x"; cache.Get(k) }`, []string{bad}},
		{"declared without value", `func f() { var k string; cache.Get(k) }`, []string{bad}},
		{"one branch bad", `func f(ws uuid.UUID, c bool) { k := "raw"; if c { k = tenantcache.Key(ws, "k") }; cache.Get(k) }`, []string{bad}},
		{"multi-value", `func f() { k, err := mk(); _ = err; cache.Get(k) }`, []string{bad}},
		{"range over foreign slice", `func f(ids []string) { for _, k := range ids { cache.Get(k) } }`, []string{bad}},
		{"range over cache keys", `func f() { for k := range userCache { delete(userCache, k) } }`, nil},
		{"address taken", `func f(ws uuid.UUID) { k := tenantcache.Key(ws, "k"); p := &k; *p = "raw"; cache.Get(k) }`, []string{bad}},
		{"chain of variables", `func f(ws uuid.UUID) { a := tenantcache.Key(ws, "k"); b := a; cache.Get(b) }`, nil},
		{"chain with bad link", `func f() { a := "raw"; b := a; cache.Get(b) }`, []string{bad}},
		{"closure parameter", `func f() { g := func(k string) { cache.Get(k) }; g("x") }`, []string{bad}},
	})
}

func TestHelperFunctions(t *testing.T) {
	runCases(t, []tcase{
		{"helper returning Key", `func ck(ws uuid.UUID) string { return tenantcache.Key(ws, "k") }
func f(ws uuid.UUID) { cache.Get(ck(ws)) }`, nil},
		{"helper returning Sprintf", `func ck(ws uuid.UUID) string { return fmt.Sprintf("t:%s", ws) }
func f(ws uuid.UUID) { cache.Get(ck(ws)) }`, []string{bad}},
		{"helper with one bad return", `func ck(ws uuid.UUID, c bool) string { if c { return "x" }; return tenantcache.Key(ws, "k") }
func f(ws uuid.UUID) { cache.Get(ck(ws, true)) }`, []string{bad}},
		{"method helper", `type S struct{}
func (S) ck(ws uuid.UUID) string { return tenantcache.Key(ws, "k") }
func f(s S, ws uuid.UUID) { cache.Get(s.ck(ws)) }`, nil},
		{"same name method one bad", `type S struct{}
type T struct{}
func (S) ck(ws uuid.UUID) string { return tenantcache.Key(ws, "k") }
func (T) ck(ws uuid.UUID) string { return "raw" }
func f(s S, ws uuid.UUID) { cache.Get(s.ck(ws)) }`, []string{bad}},
		{"mutual recursion terminates", `func a(ws uuid.UUID) string { return b(ws) }
func b(ws uuid.UUID) string { return a(ws) }
func f(ws uuid.UUID) { cache.Get(a(ws)) }`, []string{bad}},
		{"unexported param, good callers", `func load(k string) { cache.Get(k) }
func f(ws uuid.UUID) { load(tenantcache.Key(ws, "k")) }`, nil},
		{"unexported param, one bad caller", `func load(k string) { cache.Get(k) }
func f(ws uuid.UUID) { load(tenantcache.Key(ws, "k")); load("raw") }`, []string{bad}},
		{"unexported param, no caller", `func load(k string) { cache.Get(k) }`, []string{bad}},
		{"exported param", `func Load(k string) { cache.Get(k) }
func f(ws uuid.UUID) { Load(tenantcache.Key(ws, "k")) }`, []string{bad}},
	})
}
