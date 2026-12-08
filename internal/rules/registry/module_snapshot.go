package registry

// Snapshot is the JSON document of GET /v1/rules/registry (schema Registry of contract/rules.yaml).
type Snapshot struct {
	Version    int             `json:"version"`
	Triggers   []TriggerSpec   `json:"triggers"`
	Actions    []ActionSpec    `json:"actions"`
	Namespaces []NamespaceSpec `json:"namespaces"`
	Filters    []string        `json:"filters"`
}

// Snapshot returns a copy of the registry in its wire form.
func (r *Registry) Snapshot() Snapshot {
	return Snapshot{Version: Version, Triggers: r.Triggers(), Actions: r.Actions(), Namespaces: r.Namespaces(), Filters: r.Filters()}
}
