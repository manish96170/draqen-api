package main

import (
	"regexp"
	"sort"

	"gopkg.in/yaml.v3"
)

// Setting is one setting_defs row (data-model 03 3.29); JSON columns are canonical JSON text.
type Setting struct {
	Module, Key, Category, ValueType, JSONSchema, Default string
	Scopes                                                []string
	InheritGroup, Writer, FeatureKey, MinPlan             string
	InstanceMax, SinceVersion, DeprecatedAt               string
	Lockable, AffectsAuthz, IsSensitive                   bool
	Src                                                   Source
}

var (
	keyRe   = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$`)
	catRe   = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	timeRe  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$`)
	valueTs = set("bool", "int", "string", "enum", "json", "uuid_ref")
	scopeTs = set("workspace", "team", "project", "role", "user")
	groups  = set("workflow", "cycles", "labels", "templates", "sla")
	planTs  = set("Free", "Pro", "Plus", "Enterprise")
	writers = set("workspace_admin", "instance_admin")
	setKeys = set("key", "category", "value_type", "json_schema", "default_value", "scopes", "inherit_group",
		"lockable", "writer", "affects_authz", "min_plan", "feature_key", "is_sensitive", "instance_max",
		"since_version", "deprecated_at")
)

func set(v ...string) map[string]bool {
	m := map[string]bool{}
	for _, s := range v {
		m[s] = true
	}
	return m
}

func parseSettings(file, module string, seq *yaml.Node, v Vocab) ([]Setting, []error) {
	var errs []error
	var out []Setting
	for _, item := range seq.Content {
		f, es := fields(file, item, setKeys)
		errs = append(errs, es...)
		s := Setting{Module: module, Src: Source{file, item.Line}}
		s.Key = str(file, f, "key", true, &errs)
		s.Category = str(file, f, "category", true, &errs)
		s.ValueType = str(file, f, "value_type", true, &errs)
		s.InheritGroup = str(file, f, "inherit_group", false, &errs)
		s.Writer = str(file, f, "writer", false, &errs)
		s.FeatureKey = str(file, f, "feature_key", false, &errs)
		s.MinPlan = str(file, f, "min_plan", false, &errs)
		s.SinceVersion = str(file, f, "since_version", false, &errs)
		s.DeprecatedAt = str(file, f, "deprecated_at", false, &errs)
		s.Lockable = boolean(file, f, "lockable", true, &errs)
		s.AffectsAuthz = boolean(file, f, "affects_authz", false, &errs)
		s.IsSensitive = boolean(file, f, "is_sensitive", false, &errs)
		s.Scopes = strList(file, f, "scopes", &errs)
		if _, ok := f["scopes"]; !ok {
			errs = append(errs, errAt(file, item.Line, "missing required field \"scopes\""))
		}
		sort.Strings(s.Scopes)
		if s.Writer == "" {
			s.Writer = "workspace_admin"
		}
		errs = append(errs, checkSetting(file, s, f, v)...)
		errs = append(errs, jsonFields(file, &s, f)...)
		out = append(out, s)
	}
	return out, errs
}

func jsonFields(file string, s *Setting, f map[string]*yaml.Node) []error {
	var errs []error
	for _, c := range []struct {
		k   string
		dst *string
		req bool
	}{{"json_schema", &s.JSONSchema, true}, {"default_value", &s.Default, true}, {"instance_max", &s.InstanceMax, false}} {
		n, ok := f[c.k]
		switch {
		case !ok && c.req:
			errs = append(errs, errAt(file, s.Src.Line, "missing required field %q", c.k))
		case ok:
			*c.dst, _ = jsonOf(file, n, c.k, &errs)
		}
	}
	return errs
}
