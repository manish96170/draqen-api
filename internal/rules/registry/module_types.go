package registry

import "github.com/manish96170/draqen-api/internal/rules/smart"

// Version is the registry version served to the builder.
const Version = 1

// Phase is the release a registry entry belongs to. Loops (Phase 4) register entries with PhaseLoops behind entitlement loops.
type Phase string

// The phases.
const (
	PhaseLaunch Phase = "launch"
	PhaseLoops  Phase = "loops"
)

// FilterField is one trigger filter the editor renders (the FilterSchema of F18 8.4).
type FilterField struct {
	Key    string   `json:"key"`
	Type   string   `json:"type"`
	Values []string `json:"values,omitempty"`
}

// TriggerSpec is one trigger (F18 8.4). Events are the catalogue event types that feed it (catalogs/events.md 4.3).
type TriggerSpec struct {
	ID          string        `json:"id"`
	LabelKey    string        `json:"label_key"`
	Phase       Phase         `json:"phase"`
	Events      []string      `json:"events"`
	SubjectType string        `json:"subject_type"`
	Namespaces  []string      `json:"namespaces"`
	Filters     []FilterField `json:"filters"`
	Entitlement string        `json:"entitlement"`
}

// ActionSpec is the skeleton of one action: its key and gating. Params schemas and behaviour are added by F18-11 and F18-12.
type ActionSpec struct {
	ID          string `json:"id"`
	LabelKey    string `json:"label_key"`
	Phase       Phase  `json:"phase"`
	Kind        string `json:"kind"`
	Entitlement string `json:"entitlement"`
}

// Leaf is one smart-value leaf. Path is a pattern: `*` matches one name segment, `[]` an index segment and a final `**`
// one or more segments. When several leaves match a path the one with the fewest wildcards wins.
type Leaf struct {
	Path  string      `json:"path"`
	Type  string      `json:"type"`
	Taint smart.Taint `json:"taint"`
}

// NamespaceSpec is one root of the smart-value namespace (F18 8.5).
type NamespaceSpec struct {
	Name          string `json:"name"`
	LabelKey      string `json:"label_key"`
	TemplatesOnly bool   `json:"templates_only"`
	Leaves        []Leaf `json:"leaves"`
}

// Spec is the input of Build. Slices are copied.
type Spec struct {
	Triggers   []TriggerSpec
	Actions    []ActionSpec
	Namespaces []NamespaceSpec
	Filters    []string
}
