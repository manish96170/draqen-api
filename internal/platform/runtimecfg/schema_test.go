package runtimecfg

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

const schemaFile = "../../../contract/draqen-config.schema.json"

func TestSchemaInSync(t *testing.T) {
	want, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("UPDATE_SCHEMA") == "1" {
		if err := os.WriteFile(schemaFile, want, 0o644); err != nil { //nolint:gosec // contract artefact, world readable by design
			t.Fatal(err)
		}
	}
	got := mustRead(t, schemaFile)
	if !bytes.Equal(got, want) {
		t.Fatal("contract/draqen-config.schema.json differs from the Config types: run UPDATE_SCHEMA=1 go test ./internal/platform/runtimecfg -run TestSchemaInSync")
	}
}

func compileSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	var doc any
	if err := json.Unmarshal(mustRead(t, schemaFile), &doc); err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("draqen-config.schema.json", doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile("draqen-config.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func yamlToAny(t *testing.T, raw []byte) any {
	t.Helper()
	var v any
	if err := yaml.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

func TestExamplesMatchSchema(t *testing.T) {
	s := compileSchema(t)
	for _, f := range exampleFiles(t) {
		if err := s.Validate(yamlToAny(t, mustRead(t, f))); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

func TestSchemaRejectsWhatTheLoaderRejects(t *testing.T) {
	s := compileSchema(t)
	base := string(mustRead(t, "../../../deploy/examples/draqen.vm.yaml"))
	for name, mut := range map[string]string{
		"unknown key": base + "\nbogus: 1\n", "bad enum": strings.Replace(base, "profile: vm", "profile: moon", 1),
		"inline secret": strings.Replace(base, "file:///etc/draqen/secrets/db_app_dsn", "host=db password=x", 1),
		"bad bound":     strings.Replace(base, "max: 10", "max: 0", 1),
	} {
		if err := s.Validate(yamlToAny(t, []byte(mut))); err == nil {
			t.Errorf("%s: schema accepted it", name)
		}
		if _, err := Load(Options{Path: "x", ReadFile: func(string) ([]byte, error) { return []byte(mut), nil }}); err == nil {
			t.Errorf("%s: loader accepted it", name)
		}
	}
}

// Every Config key must appear in the schema and the reverse: a hand edit of the contract that adds or drops a key is caught.
func TestSchemaKeysEqualTypeKeys(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal(mustRead(t, schemaFile), &doc); err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	collect(doc, "", paths)
	for _, n := range EnvNames() {
		p := strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(n, EnvPrefix), "__", "."))
		if !paths[p] {
			t.Errorf("env name %s has no schema key %s", n, p)
		}
		delete(paths, p)
	}
	for p := range paths {
		t.Errorf("schema key %s has no env override", p)
	}
}

func collect(o map[string]any, path string, out map[string]bool) {
	props, _ := o["properties"].(map[string]any)
	for k, v := range props {
		sub := v.(map[string]any)
		if _, nested := sub["properties"]; nested {
			collect(sub, join(path, k), out)
		} else {
			out[join(path, k)] = true
		}
	}
}
