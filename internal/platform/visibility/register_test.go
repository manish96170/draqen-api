package visibility

import (
	"errors"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestEntitiesYAMLMatchesTheRegistry(t *testing.T) {
	var doc struct {
		Version  int `yaml:"version"`
		Entities []struct {
			Entity string   `yaml:"entity"`
			Atom   string   `yaml:"atom"`
			Tables []string `yaml:"tables"`
		} `yaml:"entities"`
	}
	if err := yaml.Unmarshal(EntitiesYAML, &doc); err != nil || doc.Version != 1 {
		t.Fatal(err, doc.Version)
	}
	reg := DefaultRegistry()
	if len(doc.Entities) != len(reg.Entities()) || len(doc.Entities) != 4 {
		t.Fatalf("yaml lists %d entities, registry %d", len(doc.Entities), len(reg.Entities()))
	}
	for _, e := range doc.Entities {
		s, ok := reg.Get(Entity(e.Entity))
		if !ok || s.Atom != e.Atom || len(e.Tables) != 1 || e.Tables[0] != s.Table {
			t.Errorf("%s: yaml %+v, spec %+v", e.Entity, e, s)
		}
	}
}

func TestSpecIdentifiersAreValidated(t *testing.T) {
	for _, bad := range []Spec{
		{Entity: "x", Atom: "x.read", Table: "issues; DROP TABLE x"},
		{Entity: "x", Atom: "x.read", Table: "Issues"},
		{Entity: "x", Atom: "x.read", Table: "t", OrgCol: "a b"},
		{Entity: "", Atom: "x.read", Table: "t"},
		{Entity: "x", Atom: "x.read", Table: "t", L2: L2Comment},
	} {
		if err := (&Registry{}).Add(bad); !errors.Is(err, ErrBadSpec) {
			t.Errorf("%+v accepted", bad)
		}
	}
}
