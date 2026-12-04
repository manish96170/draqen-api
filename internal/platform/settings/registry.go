package settings

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	keyRE      = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$`)
	categoryRE = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	featureRE  = regexp.MustCompile(`^[a-z][a-z0-9_.]*$`)
	valueTypes = []string{"bool", "int", "string", "enum", "json", "uuid_ref"}
	allScopes  = []string{"workspace", "team", "project", "role", "user"}
	groups     = []string{"workflow", "cycles", "labels", "templates", "sla"}
	plans      = []string{"Free", "Pro", "Plus", "Enterprise"}
	writers    = []string{"workspace_admin", "instance_admin"}
)

// ErrInvalidDef marks a registry entry that fails the integrity rules of RULE-19.
var ErrInvalidDef = errors.New("settings: invalid registry entry")

// meta is the part of a setting_defs row that the frozen Def does not carry; registry_sync writes it.
type meta struct {
	writer, minPlan, sinceVersion string
	affectsAuthz                  bool
}

type registry struct {
	defs   map[Key]*Def
	sorted []*Def
	metas  map[Key]meta
}

func (r *registry) Def(key Key) (*Def, bool) {
	d, ok := r.defs[key]
	if !ok {
		return nil, false
	}
	return cloneDef(d), true
}

func (r *registry) All() []*Def {
	out := make([]*Def, len(r.sorted))
	for i, d := range r.sorted {
		out[i] = cloneDef(d)
	}
	return out
}

func cloneDef(d *Def) *Def {
	c := *d
	c.Schema = bytes.Clone(d.Schema)
	c.Default = bytes.Clone(d.Default)
	c.InstanceMax = bytes.Clone(d.InstanceMax)
	c.Scopes = append([]string(nil), d.Scopes...)
	return &c
}

func newRegistry(defs []*Def, metas map[Key]meta) (*registry, error) {
	r := &registry{defs: map[Key]*Def{}, metas: metas}
	for _, d := range defs {
		if _, dup := r.defs[d.Key]; dup {
			return nil, fmt.Errorf("%w: duplicate key %q", ErrInvalidDef, d.Key)
		}
		r.defs[d.Key] = d
		r.sorted = append(r.sorted, d)
	}
	sort.Slice(r.sorted, func(i, j int) bool { return r.sorted[i].Key < r.sorted[j].Key })
	return r, nil
}

func in(s string, set []string) bool {
	for _, v := range set {
		if v == s {
			return true
		}
	}
	return false
}

// validateDef applies the integrity rules of 03 5.3 and RULE-19: key and category shape, closed vocabularies, scopes non-empty and unique,
// a schema that compiles, a default that validates against it and has the type class of value_type, an instance cap of a known shape.
func validateDef(d *Def, m meta) error {
	bad := func(f string, a ...any) error {
		return fmt.Errorf("%w: %q: %s", ErrInvalidDef, d.Key, fmt.Sprintf(f, a...))
	}
	switch {
	case !keyRE.MatchString(string(d.Key)):
		return bad("key must be dotted lower case")
	case !categoryRE.MatchString(d.Category):
		return bad("category must be lower case")
	case !in(d.ValueType, valueTypes):
		return bad("value_type %q is not allowed", d.ValueType)
	case len(d.Scopes) == 0:
		return bad("scopes must not be empty")
	case d.InheritGroup != "" && !in(d.InheritGroup, groups):
		return bad("inherit_group %q is not allowed", d.InheritGroup)
	case d.FeatureKey != "" && !featureRE.MatchString(d.FeatureKey):
		return bad("feature_key is malformed")
	case !in(m.writer, writers) || m.minPlan != "" && !in(m.minPlan, plans):
		return bad("writer or min_plan is not allowed")
	}
	seen := map[string]bool{}
	for _, s := range d.Scopes {
		if !in(s, allScopes) || seen[s] {
			return bad("scope %q is unknown or repeated", s)
		}
		seen[s] = true
	}
	sch, err := compileSchema(d.Schema)
	if err != nil {
		return bad("json_schema does not compile: %s", firstLine(err))
	}
	if !typeClassOK(d.ValueType, d.Default) {
		return bad("default_value is not of type %s", d.ValueType)
	}
	if err := schemaOK(sch, d.Default); err != nil {
		return bad("default_value violates json_schema: %s", firstLine(err))
	}
	if len(d.InstanceMax) > 0 {
		if _, err := parseCap(d.InstanceMax); err != nil || d.ValueType != "int" {
			return bad("instance_max must be {min,max} numbers on an int key")
		}
	}
	return nil
}

func firstLine(err error) string { return strings.SplitN(err.Error(), "\n", 2)[0] }
