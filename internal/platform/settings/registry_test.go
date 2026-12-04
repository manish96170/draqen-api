package settings

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"
)

func fsOf(files map[string]string) fstest.MapFS {
	m := fstest.MapFS{}
	for k, v := range files {
		m[k] = &fstest.MapFile{Data: []byte(v)}
	}
	return m
}

func entryJSON(key, extra string) string {
	return `{"key":"` + key + `","category":"c","value_type":"bool","json_schema":{"type":"boolean"},"default_value":false,"scopes":["workspace"]` + extra + `}`
}

// RULE-19: the registry example of data-model 03 loads, sorted, with every field kept.
func TestLoadRegistryExamples(t *testing.T) {
	r, err := Load(fsOf(map[string]string{"settings.json": ex}))
	must(t, err)
	all := r.All()
	if len(all) != 14 {
		t.Fatalf("keys = %d, want 14", len(all))
	}
	for i := 1; i < len(all); i++ {
		if all[i-1].Key >= all[i].Key {
			t.Fatalf("not sorted at %s", all[i].Key)
		}
	}
	d, _ := r.Def("csat.enabled")
	if d.FeatureKey != "service_desk" || d.InheritGroup != "sla" || !d.Lockable || d.ValueType != "bool" {
		t.Fatalf("def lost fields: %+v", d)
	}
	if d, _ := r.Def("comments.allow_threads"); !d.Lockable {
		t.Fatal("lockable must default to true")
	}
	if d, _ := r.Def("team.inherit.workflow"); d.Lockable {
		t.Fatal("lockable:false must stay false")
	}
}

func TestLoadMergesModulesAndRefusesDuplicates(t *testing.T) {
	a := fsOf(map[string]string{"a.json": "[" + entryJSON("a.one", "") + "]"})
	b := fsOf(map[string]string{"b.json": "[" + entryJSON("b.one", "") + "]"})
	r, err := Load(a, b)
	must(t, err)
	if len(r.All()) != 2 {
		t.Fatal("two modules must merge")
	}
	c := fsOf(map[string]string{"c.json": "[" + entryJSON("a.one", "") + "]"})
	if _, err := Load(a, c); !errors.Is(err, ErrInvalidDef) || !strings.Contains(err.Error(), "duplicate key") {
		t.Fatalf("duplicate across modules must fail boot: %v", err)
	}
	both := fsOf(map[string]string{"x.json": "[" + entryJSON("d.one", "") + "," + entryJSON("d.one", "") + "]"})
	if _, err := Load(both); !errors.Is(err, ErrInvalidDef) {
		t.Fatalf("duplicate in one file must fail: %v", err)
	}
}

func TestLoadRefusesInvalidEntries(t *testing.T) {
	bad := map[string]string{
		"default violates schema": `{"key":"a.b","category":"c","value_type":"int","json_schema":{"type":"integer","maximum":3},"default_value":9,"scopes":["workspace"]}`,
		"default wrong class":     `{"key":"a.b","category":"c","value_type":"bool","json_schema":{},"default_value":"yes","scopes":["workspace"]}`,
		"schema does not compile": `{"key":"a.b","category":"c","value_type":"json","json_schema":{"$ref":"#/defs/missing"},"default_value":{},"scopes":["workspace"]}`,
		"empty scopes":            `{"key":"a.b","category":"c","value_type":"bool","json_schema":{},"default_value":true,"scopes":[]}`,
		"unknown scope":           `{"key":"a.b","category":"c","value_type":"bool","json_schema":{},"default_value":true,"scopes":["planet"]}`,
		"repeated scope":          `{"key":"a.b","category":"c","value_type":"bool","json_schema":{},"default_value":true,"scopes":["team","team"]}`,
		"bad key":                 `{"key":"nodot","category":"c","value_type":"bool","json_schema":{},"default_value":true,"scopes":["team"]}`,
		"bad value type":          `{"key":"a.b","category":"c","value_type":"float","json_schema":{},"default_value":1,"scopes":["team"]}`,
		"bad group":               `{"key":"a.b","category":"c","value_type":"bool","json_schema":{},"default_value":true,"scopes":["team"],"inherit_group":"access"}`,
		"unknown field":           `{"key":"a.b","category":"c","value_type":"bool","json_schema":{},"default_value":true,"scopes":["team"],"lockabel":false}`,
		"cap on a string":         `{"key":"a.b","category":"c","value_type":"string","json_schema":{},"default_value":"x","scopes":["team"],"instance_max":{"max":3}}`,
		"cap with extra field":    `{"key":"a.b","category":"c","value_type":"int","json_schema":{},"default_value":1,"scopes":["team"],"instance_max":{"limit":3}}`,
		"bad writer":              `{"key":"a.b","category":"c","value_type":"bool","json_schema":{},"default_value":true,"scopes":["team"],"writer":"root"}`,
		"missing default":         `{"key":"a.b","category":"c","value_type":"bool","json_schema":{},"scopes":["team"]}`,
	}
	for name, e := range bad {
		if _, err := Load(fsOf(map[string]string{"x.json": "[" + e + "]"})); !errors.Is(err, ErrInvalidDef) {
			t.Errorf("%s: want ErrInvalidDef, got %v", name, err)
		}
	}
	if _, err := Load(fsOf(map[string]string{"x.json": "[] []"})); !errors.Is(err, ErrInvalidDef) {
		t.Error("two JSON values in one file must fail")
	}
	if _, err := Load(nil); !errors.Is(err, ErrInvalidDef) {
		t.Error("a nil file system must fail")
	}
}

// The $ref of the 03 shell.layout example points at a defs block no file provides: it fails closed (U41 owns the shared definitions).
func TestLoadRefusesUnresolvedRefOfShellLayout(t *testing.T) {
	e := `{"key":"shell.layout","category":"shell","value_type":"json","json_schema":{"$ref":"#/defs/shell_layout_v1"},"default_value":{"v":1,"sections":[]},"scopes":["workspace","role","user"]}`
	if _, err := Load(fsOf(map[string]string{"s.json": "[" + e + "]"})); !errors.Is(err, ErrInvalidDef) {
		t.Fatalf("unresolved $ref must fail: %v", err)
	}
}

func TestRegistryReturnsCopies(t *testing.T) {
	r := mustReg(t, ex)
	d, _ := r.Def("csat.enabled")
	d.Default[0], d.Scopes[0], d.Lockable = 'X', "hacked", false
	d2, _ := r.Def("csat.enabled")
	if string(d2.Default) != "false" || d2.Scopes[0] != "workspace" || !d2.Lockable {
		t.Fatal("a caller changed the registry through a returned Def")
	}
	r.All()[0].Key = "changed.key"
	if _, ok := r.Def("changed.key"); ok {
		t.Fatal("All leaked the internal slice")
	}
	if _, ok := r.Def("no.such"); ok {
		t.Fatal("unknown key found")
	}
}
