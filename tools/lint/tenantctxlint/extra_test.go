package main

import "testing"

func TestAccessorsAndStartup(t *testing.T) {
	runCases(t, []tcase{
		{"write through accessor", "func Cache() map[string]string { return cache }\nfunc Put(k string) { Cache()[k] = \"v\" }", []string{pw}},
		{"write through method accessor", "type S struct{}\nfunc (S) Cache() map[string]string { return cache }\nfunc Put(s S, k string) { s.Cache()[k] = \"v\" }", []string{pw}},
		{"accessor read only", "func Cache() map[string]string { return cache }\nfunc Get(k string) string { return Cache()[k] }", nil},
		{"main may set up globals", `func main() { cache = nil }`, nil},
		{"main with tenant data", `func main() { cache[userID] = "x" }`, []string{tw}},
		{"setter prefix", `func SetThing(v map[string]string) { cache = v }`, nil},
		{"prefix is not a word", `func Settle(v map[string]string) { cache = v }`, []string{pw}},
		{"tier via EqualFold", "package svc\nimport \"strings\"\nfunc f(tier string) bool { return strings.EqualFold(tier, \"a\") }\n", []string{tb}},
	})
	runWith(t, map[string]string{"internal/store/s.go": "package store\nvar Cache = map[string]string{}\nfunc All() map[string]string { return Cache }\n"}, []tcase{
		{"foreign accessor write", "package svc\nimport \"example.test/m/internal/store\"\nfunc Put(k string) { store.All()[k] = \"v\" }\n", []string{pw}},
	})
}
