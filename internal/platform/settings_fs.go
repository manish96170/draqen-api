package platform

import (
	"encoding/json"
	"io/fs"
	"testing/fstest"

	"github.com/manish96170/draqen-api/internal/gen"
)

// settingsFS renders the generated setting rows (internal/<module>/registry/settings.yaml, merged into internal/gen) as the JSON registry file
// that settings.Load reads, so the boot registry and the setting_defs sync come from the same rows.
func settingsFS(rows []gen.RegistrySetting) (fs.FS, error) {
	type entry struct {
		Key          string          `json:"key"`
		Category     string          `json:"category"`
		ValueType    string          `json:"value_type"`
		JSONSchema   json.RawMessage `json:"json_schema"`
		DefaultValue json.RawMessage `json:"default_value"`
		Scopes       []string        `json:"scopes"`
		InheritGroup string          `json:"inherit_group,omitempty"`
		Lockable     bool            `json:"lockable"`
		Writer       string          `json:"writer"`
		AffectsAuthz bool            `json:"affects_authz,omitempty"`
		MinPlan      string          `json:"min_plan,omitempty"`
		FeatureKey   string          `json:"feature_key,omitempty"`
		IsSensitive  bool            `json:"is_sensitive,omitempty"`
		InstanceMax  json.RawMessage `json:"instance_max,omitempty"`
		SinceVersion string          `json:"since_version,omitempty"`
		Owner        string          `json:"owner,omitempty"`
	}
	es := make([]entry, 0, len(rows))
	for _, r := range rows {
		if r.DeprecatedAt != "" {
			continue
		}
		e := entry{Key: r.Key, Category: r.Category, ValueType: r.ValueType, JSONSchema: json.RawMessage(r.JSONSchema), DefaultValue: json.RawMessage(r.Default),
			Scopes: r.Scopes, InheritGroup: r.InheritGroup, Lockable: r.Lockable, Writer: r.Writer, AffectsAuthz: r.AffectsAuthz, MinPlan: r.MinPlan,
			FeatureKey: r.FeatureKey, IsSensitive: r.IsSensitive, SinceVersion: r.SinceVersion, Owner: r.Module}
		if r.InstanceMax != "" {
			e.InstanceMax = json.RawMessage(r.InstanceMax)
		}
		es = append(es, e)
	}
	b, err := json.Marshal(es)
	if err != nil {
		return nil, err
	}
	return fstest.MapFS{"registry.json": {Data: b}}, nil
}
