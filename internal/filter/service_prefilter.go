package filter

import "context"

// prefilterKeys are the issue fields an event snapshot can decide (F07 8.6): team, state.type (and state), priority, assignee,
// project, cycle, labels, customer, issue_type and channel. Aliases are parser-only: a Normalized document uses the canonical keys.
var prefilterKeys = map[string]bool{
	"team": true, "state": true, "priority": true, "assignee": true, "project": true, "cycle": true,
	"labels": true, "customer": true, "issue_type": true, "channel": true,
}

var prefilterOps = map[string]bool{"eq": true, "neq": true, "in": true, "nin": true, "null": true, "lt": true, "lte": true, "gt": true, "gte": true}

// Prefilter returns a necessary-condition check of n for the view matcher (F07 8.6). It keeps the conjunctive top-level constraints
// (keys of the root object and elements of a root `and`, never anything under `or`) on the fields above whose operands the snapshot
// can decide without a lookup: UUIDs, numbers, enum values and null tests; `me`, `mine`, keys, `current` and every other named value
// is skipped. The check answers TriFalse only when a kept constraint is definitely violated, otherwise TriUnknown, never TriTrue:
// a View that passes still needs the authoritative SQL probe. Prefilter is sound: whenever it answers TriFalse, Evaluate does not
// return true for the same snapshot (property test). Only issues have a matcher; other entities always answer TriUnknown.
func Prefilter(e Entity, n Normalized) func(row Snapshot) Tri {
	var parts []map[string]any
	if e == EntityIssue {
		collectParts(n.AST, &parts, 1)
	}
	if len(parts) == 0 {
		return func(Snapshot) Tri { return TriUnknown }
	}
	sc := scp{fields: Registry(e)}
	return func(row Snapshot) Tri {
		r := newRun(context.Background(), EvalCtx{})
		for _, p := range parts {
			if t, err := r.filter(sc, p, row, 1); err == nil && t == TriFalse {
				return TriFalse
			}
		}
		return TriUnknown
	}
}

func collectParts(f map[string]any, out *[]map[string]any, depth int) {
	if depth > MaxDepth || len(*out) >= MaxComparators {
		return
	}
	keep := map[string]any{}
	for k, v := range f {
		if k == "and" {
			arr, _ := v.([]any)
			for _, el := range arr {
				if m, ok := el.(map[string]any); ok {
					collectParts(m, out, depth+1)
				}
			}
			continue
		}
		if !prefilterKeys[k] {
			continue
		}
		if c := decidable(k, v); len(c) > 0 {
			keep[k] = c
		}
	}
	if len(keep) > 0 {
		*out = append(*out, keep)
	}
}

// decidable keeps the comparators of one field object whose operands need no lookup.
func decidable(key string, v any) map[string]any {
	obj, _ := v.(map[string]any)
	out := map[string]any{}
	for op, operand := range obj {
		switch {
		case prefilterOps[op] && literal(key, op, operand):
			out[op] = operand
		case key == "state" && op == "type":
			if t := decidable("type", operand); len(t) > 0 {
				out[op] = t
			}
		}
	}
	return out
}

// literal reports whether the operand is decidable on its own: a boolean for null, a number for priority, a UUID or an enum word for
// state.type, a list of such for in and nin.
func literal(key, op string, v any) bool {
	if op == "in" || op == "nin" {
		arr, ok := v.([]any)
		if !ok {
			return false
		}
		for _, el := range arr {
			if !literal(key, "eq", el) {
				return false
			}
		}
		return true
	}
	switch t := v.(type) {
	case bool:
		return op == "null"
	case string:
		if key == "channel" {
			return op != "null"
		}
		if key == "type" {
			return has(states, t)
		}
		return key != "priority" && op != "null" && uuidRe.MatchString(t)
	}
	_, ok := asFloat(v)
	return ok && key == "priority"
}
