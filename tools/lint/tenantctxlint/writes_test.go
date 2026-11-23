package main

import "testing"

func TestWriteWithoutNameExemptions(t *testing.T) {
	runCases(t, []tcase{
		{"B04 a Set function is not a start-up proof", "var data = map[string]string{}\nfunc SetData(id, body string) { data[id] = body }\n", []string{"2:pkg-var-written"}},
		{"B04 Register, Init, Configure, Setup, Reset names prove nothing", "var data = map[string]string{}\nfunc RegisterData(id, b string) { data[id] = b }\nfunc InitData(id, b string) { data[id] = b }\nfunc ConfigureData(id, b string) { data[id] = b }\nfunc SetupData(id, b string) { data[id] = b }\nfunc ResetData(id, b string) { data[id] = b }\n", []string{"2:pkg-var-written", "3:pkg-var-written", "4:pkg-var-written", "5:pkg-var-written", "6:pkg-var-written"}},
		{"B04 a function that only init calls is start-up", "var data = map[string]string{}\nfunc load(id, b string) { data[id] = b }\nfunc init() { load(\"a\", \"b\") }\n", nil},
		{"B04 a function init and a handler call is not", "var data = map[string]string{}\nfunc load(id, b string) { data[id] = b }\nfunc init() { load(\"a\", \"b\") }\nfunc Handle(id, b string) { load(id, b) }\n", []string{"2:pkg-var-written"}},
		{"B04 a function started with go is not", "var data = map[string]string{}\nfunc load(id, b string) { data[id] = b }\nfunc init() { go load(\"a\", \"b\") }\n", []string{"2:pkg-var-written"}},
		{"B04 a closure in init is not", "var data = map[string]string{}\nfunc init() { go func(id string) { data[id] = id }(\"a\") }\n", []string{"2:pkg-var-written"}},
		{"B04 a function used as a value is not", "var data = map[string]string{}\nfunc load(id, b string) { data[id] = b }\nfunc init() { load(\"a\", \"b\") }\nvar h = load\n", []string{"2:pkg-var-written"}},
		{"B04 main of a command is start-up", "package main\n\nvar data = map[string]string{}\n\nfunc main() { data[\"a\"] = \"b\" }\n", nil},
		{"B04 a generic holder behind a neutral name", "type Box[T any] struct{ Value T }\nvar data Box[string]\nfunc SetData(s string) { data.Value = s }\n", []string{"3:pkg-var-written"}},
		{"B04 an embedded holder", "type inner struct{ Value string }\ntype box struct{ inner }\nvar data box\nfunc SetData(s string) { data.Value = s }\n", []string{"4:pkg-var-written"}},
	})
}

func TestUnrecognisedMutators(t *testing.T) {
	const store = "type store struct{ m map[string]string }\nfunc (s *store) Remember(k, v string) { s.m[k] = v }\nfunc (s *store) Set(k, v string) { s.m[k] = v }\nfunc (s *store) Peek(k string) string { return s.m[k] }\nvar data = store{m: map[string]string{}}\n"
	runCases(t, []tcase{
		{"B05 a method that is not in any list", store + "func save(id, body string) { data.Remember(id, body) }\n", []string{"6:pkg-var-written"}},
		{"B05 a method value", store + "func save(id, body string) { f := data.Set; f(id, body) }\n", []string{"6:pkg-var-written"}},
		{"B05 a read-only method is not a write", store + "func get(id string) string { return data.Peek(id) }\n", nil},
		{"B05 a local alias of a map", "var data = map[string]string{}\nfunc save(id, b string) { m := data; m[id] = b }\n", []string{"2:pkg-var-written"}},
		{"B05 a pointer to the state", "var data = map[string]string{}\nfunc save(id, b string) { p := &data; (*p)[id] = b }\n", []string{"2:pkg-var-written"}},
		{"B05 an accessor function", "var data = map[string]string{}\nfunc table() map[string]string { return data }\nfunc save(id, b string) { table()[id] = b }\n", []string{"3:pkg-var-written"}},
		{"B05 a mutating helper receiving the map", "var data = map[string]string{}\nfunc put(m map[string]string, k, v string) { m[k] = v }\nfunc save(id, b string) { put(data, id, b) }\n", []string{"3:pkg-var-written"}},
		{"B05 delete and clear", "var data = map[string]string{}\nfunc drop(id string) { delete(data, id) }\n", []string{"2:pkg-var-written"}},
		{"B05 a counter that takes no caller data is benign", "var n int\nfunc bump() { n++ }\n", nil},
		{"B05 a context parameter does not taint a write", "var shared *int\nfunc build(ctx context.Context) { shared = new(int); _ = ctx }\n", nil},
		{"B05 sync.Map held in a variable", "var data sync.Map\nfunc save(id, b string) { data.Store(id, b) }\n", []string{"1:pkg-var-tenant", "2:tenant-write"}},
	})
}

func TestEvidence(t *testing.T) {
	runCases(t, []tcase{
		{"a uuid variable", "var ws uuid.UUID\n", []string{"1:pkg-var-tenant"}},
		{"a context variable", "var c context.Context\n", []string{"1:pkg-var-tenant"}},
		{"a tenant named variable", "var currentTenant string\n", []string{"1:pkg-var-tenant"}},
		{"a tenant write at start-up is still a finding", "var seen = map[uuid.UUID]bool{}\nfunc init() { seen[uuid.New()] = true }\n", []string{"1:pkg-var-tenant", "2:tenant-write"}},
		{"M01 an embedded statement is not tenant data", "package svc\n\nimport _ \"embed\"\n\n//go:embed q.sql\nvar tenantRLSSQL string\n", nil},
		{"error values and regexps are immutable", "package svc\n\nimport (\n\t\"errors\"\n\t\"regexp\"\n)\n\nvar ErrUserGone = errors.New(\"gone\")\nvar userRE = regexp.MustCompile(`u`)\n", nil},
		{"a static table that nothing writes", "var userKinds = map[string]int{\"a\": 1}\n", nil},
		{"M01 a lifecycle write fed only by a context", "var sharedConn *int\nfunc get(ctx context.Context) *int { sharedConn = start(ctx); return sharedConn }\nfunc start(ctx context.Context) *int { return new(int) }\n", nil},
	})
}

func TestWriteToAnotherPackagesVariable(t *testing.T) {
	extra := map[string]string{"internal/other/o.go": "package other\n\nvar Data = map[string]string{}\n"}
	runWith(t, extra, []tcase{
		{"B05 a write to another package's variable", "package svc\n\nimport \"" + mod + "/internal/other\"\n\nfunc save(id, b string) { other.Data[id] = b }\n", []string{"5:pkg-var-written"}},
	})
}
