package platform

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

// The four rows of data-model 03 3.29.1 (F00-settings-rows): type, default, scope chain, inherit group, lock.
func TestWireLoadsTheSettingsRegistryRows(t *testing.T) {
	o := Wire(bootstrap.Options{})
	reg, err := settings.Load(o.SettingsFS...)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		key           settings.Key
		valueType     string
		def           string
		scopes        []string
		group         string
		lockable      bool
		schemaContain string
	}{
		{"cycles.enabled", "bool", `false`, []string{"workspace", "team"}, "cycles", false, ""},
		{"cycles.cooldown_days", "int", `0`, []string{"workspace", "team"}, "cycles", false, `"maximum":14`},
		{"regional.timezone", "string", `"UTC"`, []string{"team"}, "", false, ""},
		{"workflow.transition_mode", "enum", `"free"`, []string{"workspace", "team"}, "workflow", true, `"strict"`},
	}
	for _, w := range want {
		d, ok := reg.Def(w.key)
		if !ok {
			t.Errorf("%s is not in the registry", w.key)
			continue
		}
		scopes := append([]string(nil), d.Scopes...)
		if d.ValueType != w.valueType || string(d.Default) != w.def || d.InheritGroup != w.group || d.Lockable != w.lockable || len(scopes) != len(w.scopes) {
			t.Errorf("%s: %+v", w.key, d)
		}
		for _, s := range w.scopes {
			if !contains(scopes, s) {
				t.Errorf("%s: scope %s missing from %v", w.key, s, scopes)
			}
		}
		if w.schemaContain != "" && !strings.Contains(string(d.Schema), w.schemaContain) {
			t.Errorf("%s: schema %s lacks %s", w.key, d.Schema, w.schemaContain)
		}
	}
}

func TestWireKeepsACallerSettingsFS(t *testing.T) {
	own := fstest.MapFS{"own.json": {Data: []byte(`[{"key":"own.flag","category":"own","value_type":"bool","json_schema":{"type":"boolean"},"default_value":false,"scopes":["workspace"]}]`)}}
	o := Wire(bootstrap.Options{SettingsFS: []fs.FS{own}})
	reg, err := settings.Load(o.SettingsFS...)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Def("own.flag"); !ok {
		t.Error("the caller-supplied registry is gone")
	}
	if _, ok := reg.Def("cycles.enabled"); ok {
		t.Error("Wire added the generated rows to a caller-supplied registry")
	}
}

func TestSettingsFSSkipsDeprecatedRows(t *testing.T) {
	rows := append([]gen.RegistrySetting(nil), gen.RegistrySettings...)
	rows[0].DeprecatedAt = "2026-01-01T00:00:00Z"
	fsys, err := settingsFS(rows)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := settings.Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Def(settings.Key(rows[0].Key)); ok {
		t.Errorf("deprecated %s was loaded", rows[0].Key)
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
