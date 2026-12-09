package migrate

import (
	"os"
	"strings"
	"testing"
)

func TestRepoModulesLoad(t *testing.T) {
	data, err := os.ReadFile("../../../db/migrations/modules.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mods, err := LoadModules(data)
	if err != nil {
		t.Fatal(err)
	}
	if mods[0].Name != "platform" || len(mods) < 50 {
		t.Fatalf("platform must be first, got %q of %d", mods[0].Name, len(mods))
	}
}

func TestLoadModulesRejects(t *testing.T) {
	cases := map[string]string{
		"cycle":           "modules:\n- {name: platform, depends: []}\n- {name: a, depends: [platform, b]}\n- {name: b, depends: [a]}\n",
		"unknown dep":     "modules:\n- {name: platform, depends: []}\n- {name: a, depends: [platform, zzz]}\n",
		"duplicate":       "modules:\n- {name: platform, depends: []}\n- {name: platform, depends: []}\n",
		"no platform":     "modules:\n- {name: a, depends: []}\n",
		"platform second": "modules:\n- {name: a, depends: [platform]}\n- {name: platform, depends: []}\n",
		"platform deps":   "modules:\n- {name: platform, depends: [a]}\n- {name: a, depends: [platform]}\n",
		"detached":        "modules:\n- {name: platform, depends: []}\n- {name: a, depends: []}\n",
		"traversal":       "modules:\n- {name: platform, depends: []}\n- {name: ../x, depends: [platform]}\n",
		"upper":           "modules:\n- {name: platform, depends: []}\n- {name: Issues, depends: [platform]}\n",
		"unknown field":   "modules:\n- {name: platform, depends: [], extra: 1}\n",
		"empty":           "modules: []\n",
		"not yaml":        "\t: [",
	}
	for name, src := range cases {
		if _, err := LoadModules([]byte(src)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestTopologicalOrder(t *testing.T) {
	src := "modules:\n- {name: platform, depends: []}\n- {name: c, depends: [b]}\n- {name: b, depends: [a]}\n- {name: a, depends: [platform]}\n"
	mods, err := LoadModules([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range mods {
		names = append(names, m.Name)
	}
	if strings.Join(names, ",") != "platform,a,b,c" {
		t.Fatalf("order %v", names)
	}
	if cl := Closure(mods, "c"); !cl["a"] || !cl["b"] || !cl["platform"] || cl["c"] {
		t.Fatalf("closure %v", cl)
	}
}

func TestRepoModuleOrderR1Prime(t *testing.T) {
	data, err := os.ReadFile("../../../db/migrations/modules.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mods, err := LoadModules(data)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range mods[:32] {
		names = append(names, m.Name)
	}
	const want = "platform auth identity config issues issuedetail comments timelog attachments richtext workflow fields gates filter views " +
		"search issueviews sortkey triage navigation myissues home planning cycles releases docs collab kb sla customers email desk"
	if got := strings.Join(names, " "); got != want {
		t.Fatalf("module order changed:\n%s\nwant\n%s", got, want)
	}
}
