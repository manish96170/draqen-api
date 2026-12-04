package settings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
)

// entry is one element of a registry file as authored in 03 3.29 (plus owner). Unknown fields are refused, so a typo cannot silently drop a rule.
type entry struct {
	Key          Key             `json:"key"`
	Category     string          `json:"category"`
	ValueType    string          `json:"value_type"`
	JSONSchema   json.RawMessage `json:"json_schema"`
	DefaultValue json.RawMessage `json:"default_value"`
	Scopes       []string        `json:"scopes"`
	InheritGroup string          `json:"inherit_group"`
	Lockable     *bool           `json:"lockable"`
	Writer       string          `json:"writer"`
	AffectsAuthz bool            `json:"affects_authz"`
	MinPlan      string          `json:"min_plan"`
	FeatureKey   string          `json:"feature_key"`
	IsSensitive  bool            `json:"is_sensitive"`
	InstanceMax  json.RawMessage `json:"instance_max"`
	SinceVersion string          `json:"since_version"`
	Owner        string          `json:"owner"`
}

func (e entry) build() (*Def, meta) {
	lock := e.Lockable == nil || *e.Lockable
	w := e.Writer
	if w == "" {
		w = "workspace_admin"
	}
	d := &Def{Key: e.Key, Category: e.Category, ValueType: e.ValueType, Schema: e.JSONSchema, Default: e.DefaultValue, Scopes: e.Scopes,
		InheritGroup: e.InheritGroup, Lockable: lock, FeatureKey: e.FeatureKey, Sensitive: e.IsSensitive, InstanceMax: e.InstanceMax, Owner: e.Owner}
	return d, meta{writer: w, minPlan: e.MinPlan, sinceVersion: e.SinceVersion, affectsAuthz: e.AffectsAuthz}
}

// Load merges every *.json file of every fs (internal/<module>/settings/*.json, each a JSON array of entries). A duplicate key across files or
// modules, a default that violates its schema, an unknown field or any invalid entry fails the load (RULE-19); nothing is skipped.
func Load(fsys ...fs.FS) (Registry, error) {
	var es []entry
	where := map[Key]string{}
	for i, f := range fsys {
		if f == nil {
			return nil, fmt.Errorf("%w: file system %d is nil", ErrInvalidDef, i)
		}
		files, err := fs.Glob(f, "*.json")
		if err != nil {
			return nil, err
		}
		sub, _ := fs.Glob(f, "*/*.json")
		sort.Strings(files)
		for _, name := range append(files, sub...) {
			b, err := fs.ReadFile(f, name)
			if err != nil {
				return nil, err
			}
			got, err := decodeFile(b)
			if err != nil {
				return nil, fmt.Errorf("%w: %s: %s", ErrInvalidDef, path.Join(fmt.Sprint(i), name), err)
			}
			for _, e := range got {
				if prev, dup := where[e.Key]; dup {
					return nil, fmt.Errorf("%w: duplicate key %q in %d/%s and %s", ErrInvalidDef, e.Key, i, name, prev)
				}
				where[e.Key] = fmt.Sprintf("%d/%s", i, name)
			}
			es = append(es, got...)
		}
	}
	return fromEntries(es)
}

func decodeFile(b []byte) ([]entry, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var es []entry
	if err := dec.Decode(&es); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("more than one JSON value")
	}
	return es, nil
}

func fromEntries(es []entry) (Registry, error) {
	var defs []*Def
	metas := map[Key]meta{}
	for _, e := range es {
		d, m := e.build()
		if err := validateDef(d, m); err != nil {
			return nil, err
		}
		defs = append(defs, d)
		metas[d.Key] = m
	}
	return newRegistry(defs, metas)
}
