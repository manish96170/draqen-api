package filter

import (
	"encoding/json"
	"os"
	"testing"
)

const fixturePath = "../../contract/conformance/query/registry.fixture.json"

type fixtureDoc struct {
	Note            string                        `json:"note"`
	RegistryVersion string                        `json:"registry_version"`
	Limits          LimitsInfo                    `json:"limits"`
	Operators       map[string]OpInfo             `json:"operators"`
	Entities        map[Entity]map[string][]Field `json:"entities"`
}

func buildFixture() fixtureDoc {
	d := fixtureDoc{Note: "Generated from internal/filter by TestRegistryFixtureIsCurrent (set UPDATE_FIXTURE=1 to rewrite). Shape of a field entry: features/F07-filters-search-views.md 4.6. Bump registry_version through the code, never by hand.",
		Limits: Limits(), Operators: operatorInfo, Entities: map[Entity]map[string][]Field{}}
	for _, e := range []Entity{EntityIssue, EntityProject, EntityCustomer} {
		d.Entities[e] = map[string][]Field{"fields": Registry(e)}
	}
	d.RegistryVersion = Version(EntityIssue) + "." + Version(EntityProject) + "." + Version(EntityCustomer)
	return d
}

func TestRegistryFixtureIsCurrent(t *testing.T) {
	want, err := json.MarshalIndent(buildFixture(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	if os.Getenv("UPDATE_FIXTURE") == "1" {
		if err := os.WriteFile(fixturePath, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatal("registry.fixture.json is stale: run UPDATE_FIXTURE=1 go test ./internal/filter -run FixtureIsCurrent (and note the registry_version change)")
	}
}
