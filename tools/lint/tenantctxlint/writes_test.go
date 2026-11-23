package main

import "testing"

func TestWritesToPackageState(t *testing.T) {
	runCases(t, []tcase{
		{"init with tenant data", `func init() { cache[workspaceID] = "v" }`, []string{tw}},
		{"init without tenant data", `func init() { cache["a"] = "b" }`, nil},
		{"init with tenant value", `func init() { cache["a"] = userName }`, []string{tw}},
		{"handler write", `func Put(k, v string) { cache[k] = v }`, []string{pw}},
		{"handler write with ctx", `func Put(ctx context.Context, k, v string) { cache[k] = v }`, []string{tw}},
		{"handler write with tenant param", `func Put(ws, v string) { cache[ws] = v }`, []string{tw}},
		{"registry start-up write", `func RegisterThing(k, v string) { cache[k] = v }`, nil},
		{"register with tenant data", `func RegisterThing(workspace, v string) { cache[workspace] = v }`, []string{tw}},
		{"configure store", "var cur atomic.Pointer[Config]\nfunc Configure(c Config) { cur.Store(&c) }", nil},
		{"method store from handler", "var cur atomic.Pointer[Config]\nfunc Handle(c Config) { cur.Store(&c) }", []string{pw}},
		{"delete", `func f() { delete(cache, "k") }`, []string{pw}},
		{"clear", `func f() { clear(cache) }`, []string{pw}},
		{"reassign", `func f() { cache = nil }`, []string{pw}},
		{"inc", "var hits int\nfunc f() { hits++ }", []string{pw}},
		{"address passed", "var state S\nfunc f(b []byte) { json.Unmarshal(b, &state) }", []string{pw}},
		{"field write", "var st S\nfunc f() { st.n = 1 }", []string{pw}},
		{"local alias map", `func f(k string) { m := cache; m[k] = "v" }`, []string{pw}},
		{"local alias chain", `func f(k string) { a := cache; b := a; b[k] = "v" }`, []string{pw}},
		{"alias via pointer", `func f(k string) { p := &cache; (*p)[k] = "v" }`, []string{pw}},
		{"alias rebinding is not a write", `func f() { m := cache; m = nil; _ = m }`, nil},
		{"closure write", `func f(k string) { go func() { cache[k] = "v" }() }`, []string{pw}},
		{"package var initializer closure", `var _ = func() int { cache[workspaceID] = "v"; return 1 }()`, []string{tw}},
		{"local shadows package var", `func f() { cache := map[string]string{}; cache["a"] = "b" }`, nil},
		{"param shadows package var", `func f(cache map[string]string) { cache["a"] = "b" }`, nil},
		{"read only", `func f(k string) string { return cache[k] }`, nil},
		{"method on type writes", `type T struct{}
func (T) Put(k string) { cache[k] = "v" }`, []string{pw}},
	})
	runWith(t, map[string]string{"internal/svc/a.go": "package svc\nvar cache = map[string]string{}\n"}, []tcase{
		{"write in other file of the package", "package svc\nfunc Put(k string) { cache[k] = \"v\" }\n", []string{pw}},
	})
}

func TestWritesToOtherPackageVariables(t *testing.T) {
	store := map[string]string{"internal/store/s.go": "package store\nvar Cache = map[string]string{}\nvar X = 1\n"}
	imp := "package svc\nimport \"example.test/m/internal/store\"\nimport alias \"example.test/m/internal/store\"\nimport . \"example.test/m/internal/store\"\n"
	runWith(t, store, []tcase{
		{"foreign write", imp + "func Put(k string) { store.Cache[k] = \"v\" }", []string{pw}},
		{"foreign aliased write", imp + "func Put(k string) { alias.Cache[k] = \"v\" }", []string{pw}},
		{"foreign init write with tenant", imp + "func init() { store.Cache[workspaceID] = \"v\" }", []string{tw}},
		{"foreign init write plain", imp + "func init() { store.Cache[\"a\"] = \"v\" }", nil},
		{"foreign reassign", imp + "func Put() { store.X = 2 }", []string{pw}},
		{"foreign shadowed import", imp + "func Put(store T) { store.Cache[\"a\"] = \"v\" }", nil},
		{"foreign dot-imported write", imp + "func Put(k string) { Cache[k] = \"v\" }", []string{pw}},
		{"foreign dot-imported write", imp + "func Put(k string) { Cache[k] = \"v\" }", []string{pw}},
		{"foreign read", imp + "func Get(k string) string { return store.Cache[k] }", nil},
	})
}
