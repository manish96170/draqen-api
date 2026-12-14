package fieldcfg

import (
	"slices"
	"strings"
)

// payloadAliases maps the PATCH and create body keys of F04 (replacement, add_*, remove_*, id suffixed spellings) to the built-in registry key.
var payloadAliases = map[string]string{
	"status_id": "status", "issue_type_id": "issue_type", "assignee": "assignees", "assignee_id": "assignees", "assignee_ids": "assignees",
	"primary_assignee_id": "assignees", "add_assignee_ids": "assignees", "remove_assignee_ids": "assignees",
	"label_ids": "labels", "add_label_ids": "labels", "remove_label_ids": "labels",
	"component_ids": "components", "add_component_ids": "components", "remove_component_ids": "components",
	"project_id": "project", "milestone_id": "milestone", "cycle_id": "cycle", "parent_id": "parent", "reporter_id": "reporter",
	"resolution_id": "resolution", "estimate_points": "estimate", "original_estimate_s": "original_estimate",
	"remaining_estimate_s": "remaining_estimate", "time_spent_s": "time_spent",
}

// CanonicalKey is the field reference of a built-in ("builtin:<key>") or custom ("custom:<key>") field; kind is KindBuiltin or KindCustom.
func CanonicalKey(kind, key string) string {
	if kind == KindCustom {
		return CustomRef(key)
	}
	return BuiltinRef(key)
}

// NormalizeKey does not know custom field ids (F04 keys the custom object by id): Service.Missing resolves those through KeyResolver first.
// NormalizeKey maps one raw payload key to its canonical field reference. Accepted spellings: a canonical reference, a nested custom path
// ("custom.<key>", "custom:<key>", "custom_fields.<key>"), a body alias (assignee_ids, add_label_ids, status_id, ...) and a registry key. ok is
// false for a key that names no field (expected_version, gate_override, ...), which is not a field change.
func NormalizeKey(raw string) (string, bool) {
	k := strings.TrimSpace(raw)
	if rest, ok := strings.CutPrefix(k, "builtin:"); ok {
		return builtinKey(rest)
	}
	for _, p := range []string{"custom:", "custom.", "custom_fields."} {
		if rest, ok := strings.CutPrefix(k, p); ok {
			if rest == "" {
				return "", false
			}
			return CustomRef(rest), true
		}
	}
	if a, ok := payloadAliases[k]; ok {
		k = a
	}
	return builtinKey(k)
}

func builtinKey(k string) (string, bool) {
	for i := range registry {
		if registry[i].Key == k {
			return BuiltinRef(k), true
		}
	}
	return "", false
}

// NormalizeKeys canonicalises a payload key set: sorted, deduplicated, non-fields dropped. nil stays nil (unknown, strict); an empty set stays
// a non-nil empty set (the payload changed no field).
func NormalizeKeys(raw []string) []string {
	if raw == nil {
		return nil
	}
	out := []string{}
	for _, r := range raw {
		if k, ok := NormalizeKey(r); ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
