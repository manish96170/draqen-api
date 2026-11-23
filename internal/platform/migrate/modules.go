package migrate

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"

	"gopkg.in/yaml.v3"
)

// Module is one entry of db/migrations/modules.yaml.
type Module struct {
	Name    string   `yaml:"name"`
	Owner   string   `yaml:"owner"`
	Depends []string `yaml:"depends"`
}

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// LoadModules parses modules.yaml and returns the modules in topological order (platform first). Unknown fields,
// duplicate or malformed names, unknown or self dependencies, cycles and a module that does not depend on platform are errors.
func LoadModules(data []byte) ([]Module, error) {
	var doc struct {
		Modules []Module `yaml:"modules"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("migrate: modules.yaml: %w", err)
	}
	by := map[string]Module{}
	for _, m := range doc.Modules {
		if !nameRE.MatchString(m.Name) || len(m.Name) > 40 {
			return nil, fmt.Errorf("migrate: modules.yaml: invalid module name %q", m.Name)
		}
		if _, dup := by[m.Name]; dup {
			return nil, fmt.Errorf("migrate: modules.yaml: duplicate module %q", m.Name)
		}
		by[m.Name] = m
	}
	if p, ok := by["platform"]; !ok || len(p.Depends) != 0 || len(doc.Modules) == 0 || doc.Modules[0].Name != "platform" {
		return nil, errors.New("migrate: modules.yaml: platform must be the first module and have no dependencies")
	}
	var order []Module
	state := map[string]int{}
	var visit func(name string) error
	visit = func(name string) error {
		m, ok := by[name]
		if !ok {
			return fmt.Errorf("migrate: modules.yaml: unknown dependency %q", name)
		}
		switch state[name] {
		case 1:
			return fmt.Errorf("migrate: modules.yaml: dependency cycle through %q", name)
		case 2:
			return nil
		}
		state[name] = 1
		for _, d := range m.Depends {
			if err := visit(d); err != nil {
				return err
			}
		}
		state[name] = 2
		order = append(order, m)
		return nil
	}
	for _, m := range doc.Modules {
		if err := visit(m.Name); err != nil {
			return nil, err
		}
	}
	for _, m := range order[1:] {
		if !reaches(by, m.Name, "platform", map[string]bool{}) {
			return nil, fmt.Errorf("migrate: modules.yaml: module %q must depend on platform (directly or not)", m.Name)
		}
	}
	return order, nil
}

func reaches(by map[string]Module, from, to string, seen map[string]bool) bool {
	if from == to {
		return true
	}
	if seen[from] {
		return false
	}
	seen[from] = true
	for _, d := range by[from].Depends {
		if reaches(by, d, to, seen) {
			return true
		}
	}
	return false
}

// Closure returns the transitive dependencies of module name (excluding itself).
func Closure(mods []Module, name string) map[string]bool {
	by := map[string]Module{}
	for _, m := range mods {
		by[m.Name] = m
	}
	out := map[string]bool{}
	var walk func(string)
	walk = func(n string) {
		for _, d := range by[n].Depends {
			if !out[d] {
				out[d] = true
				walk(d)
			}
		}
	}
	walk(name)
	return out
}
