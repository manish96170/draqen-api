package registry

import (
	"slices"
	"sort"

	"github.com/manish96170/draqen-api/internal/rules/smart"
)

type compiled struct {
	pat  pattern
	leaf Leaf
}

// Registry is immutable: Build copies its input, and every accessor returns copies.
type Registry struct {
	triggers   []TriggerSpec
	actions    []ActionSpec
	namespaces []NamespaceSpec
	filters    []string
	leaves     map[string][]compiled
	byEvent    map[string][]string
}

// Build validates s and returns the registry. All problems are reported together.
func Build(s Spec) (*Registry, error) {
	if err := checkSpec(s); err != nil {
		return nil, err
	}
	r := &Registry{leaves: map[string][]compiled{}, byEvent: map[string][]string{}, filters: slices.Clone(s.Filters)}
	for _, t := range s.Triggers {
		r.triggers = append(r.triggers, cloneTrigger(t))
		for _, e := range t.Events {
			if !slices.Contains(r.byEvent[e], t.ID) {
				r.byEvent[e] = append(r.byEvent[e], t.ID)
			}
		}
	}
	r.actions = slices.Clone(s.Actions)
	for _, n := range s.Namespaces {
		n.Leaves = slices.Clone(n.Leaves)
		r.namespaces = append(r.namespaces, n)
		for _, l := range n.Leaves {
			p, _ := parsePattern(l.Path)
			r.leaves[n.Name] = append(r.leaves[n.Name], compiled{p, l})
		}
		cs := r.leaves[n.Name]
		sort.SliceStable(cs, func(i, j int) bool { return cs[i].pat.wildcards < cs[j].pat.wildcards })
	}
	return r, nil
}

func cloneTrigger(t TriggerSpec) TriggerSpec {
	t.Events, t.Namespaces = slices.Clone(t.Events), slices.Clone(t.Namespaces)
	fs := make([]FilterField, len(t.Filters))
	for i, f := range t.Filters {
		f.Values = slices.Clone(f.Values)
		fs[i] = f
	}
	t.Filters = fs
	return t
}

// Triggers lists the triggers in declaration order.
func (r *Registry) Triggers() []TriggerSpec {
	out := make([]TriggerSpec, len(r.triggers))
	for i, t := range r.triggers {
		out[i] = cloneTrigger(t)
	}
	return out
}

// Trigger returns the trigger with the given id.
func (r *Registry) Trigger(id string) (TriggerSpec, bool) {
	for _, t := range r.triggers {
		if t.ID == id {
			return cloneTrigger(t), true
		}
	}
	return TriggerSpec{}, false
}

// TriggersForEvent lists the ids of the triggers fed by the event type, in declaration order.
func (r *Registry) TriggersForEvent(eventType string) []string {
	return slices.Clone(r.byEvent[eventType])
}

// Actions lists the actions in declaration order.
func (r *Registry) Actions() []ActionSpec { return slices.Clone(r.actions) }

// Action returns the action with the given key.
func (r *Registry) Action(id string) (ActionSpec, bool) {
	for _, a := range r.actions {
		if a.ID == id {
			return a, true
		}
	}
	return ActionSpec{}, false
}

// Namespaces lists the smart-value namespaces in declaration order.
func (r *Registry) Namespaces() []NamespaceSpec {
	out := make([]NamespaceSpec, len(r.namespaces))
	for i, n := range r.namespaces {
		n.Leaves = slices.Clone(n.Leaves)
		out[i] = n
	}
	return out
}

// Filters lists the smart-value filter names in declaration order.
func (r *Registry) Filters() []string { return slices.Clone(r.filters) }

// TemplatesOnly reports whether the namespace is only valid inside templates (param).
func (r *Registry) TemplatesOnly(name string) bool {
	for _, n := range r.namespaces {
		if n.Name == name {
			return n.TemplatesOnly
		}
	}
	return false
}

// Taint implements smart.Taints: the taint of the most specific leaf matching the path, false when none matches.
func (r *Registry) Taint(path []smart.Seg) (smart.Taint, bool) {
	if len(path) == 0 || path[0].IsIndex {
		return 0, false
	}
	for _, c := range r.leaves[path[0].Name] {
		if c.pat.match(path) {
			return c.leaf.Taint, true
		}
	}
	return 0, false
}

var _ smart.Taints = (*Registry)(nil)
