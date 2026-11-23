package main

import (
	"encoding/json"

	"gopkg.in/yaml.v3"
)

func checkSetting(file string, s Setting, f map[string]*yaml.Node, v Vocab) []error {
	var errs []error
	bad := func(key, format string, a ...any) {
		n := f[key]
		line := s.Src.Line
		if n != nil {
			line = n.Line
		}
		errs = append(errs, errAt(file, line, format, a...))
	}
	if s.Key != "" && !keyRe.MatchString(s.Key) {
		bad("key", "key %q must be dotted lower-case (a.b)", s.Key)
	}
	if s.Category != "" && !catRe.MatchString(s.Category) {
		bad("category", "category %q must be lower_snake", s.Category)
	}
	if s.ValueType != "" && !valueTs[s.ValueType] {
		bad("value_type", "unknown value_type %q", s.ValueType)
	}
	for _, sc := range s.Scopes {
		if !scopeTs[sc] {
			bad("scopes", "unknown scope %q", sc)
		}
	}
	for i := 1; i < len(s.Scopes); i++ {
		if s.Scopes[i] == s.Scopes[i-1] {
			bad("scopes", "duplicate scope %q", s.Scopes[i])
		}
	}
	if s.InheritGroup != "" && !groups[s.InheritGroup] {
		bad("inherit_group", "unknown inherit_group %q", s.InheritGroup)
	}
	if !writers[s.Writer] {
		bad("writer", "unknown writer %q", s.Writer)
	}
	if s.FeatureKey != "" && !v.Entitlements[s.FeatureKey] {
		bad("feature_key", "unknown entitlement key %q", s.FeatureKey)
	}
	if s.MinPlan != "" && !planTs[s.MinPlan] {
		bad("min_plan", "unknown plan %q", s.MinPlan)
	}
	if s.DeprecatedAt != "" && !timeRe.MatchString(s.DeprecatedAt) {
		bad("deprecated_at", "deprecated_at %q must be an RFC 3339 timestamp", s.DeprecatedAt)
	}
	if n, ok := f["default_value"]; ok && s.ValueType != "" {
		if msg := defaultProblem(s.ValueType, n, f["json_schema"]); msg != "" {
			bad("default_value", "default_value %s", msg)
		}
	}
	errs = append(errs, schemaErrors(file, s, f)...)
	return errs
}

// defaultProblem checks the default against the value_type (and the enum list);
// the JSON Schema check is schemaProblems.
func defaultProblem(vt string, def, schema *yaml.Node) string {
	var d any
	if def.Decode(&d) != nil {
		return "is not decodable"
	}
	switch vt {
	case "bool":
		if _, ok := d.(bool); !ok {
			return "must be a bool"
		}
	case "int":
		if _, ok := d.(int); !ok && d != nil {
			return "must be an integer or null"
		}
	case "string":
		if _, ok := d.(string); !ok {
			return "must be a string"
		}
	case "enum":
		return enumProblem(d, schema)
	}
	return ""
}

func enumProblem(d any, schema *yaml.Node) string {
	var sc struct {
		Enum []any `yaml:"enum"`
	}
	if schema == nil || schema.Decode(&sc) != nil || len(sc.Enum) == 0 {
		return "of an enum setting needs json_schema.enum"
	}
	want, _ := json.Marshal(d)
	for _, e := range sc.Enum {
		if got, _ := json.Marshal(e); string(got) == string(want) {
			return ""
		}
	}
	return "is not one of json_schema.enum"
}
