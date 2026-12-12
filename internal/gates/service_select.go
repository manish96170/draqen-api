package gates

import (
	"bytes"
	"context"
	"slices"
	"strings"
)

// Select returns the gates a change into T from F runs (RULE-16): enabled gates of the exact edge (F,T) plus those of the wildcard edge (NULL,T),
// a disabled edge contributing none, a gate with when_filter only when the Matcher says After matches, ordered by position then id. A gate whose
// type is not registered is kept (it fails closed in the evaluator); a registered type that does not apply on this operation is dropped.
func Select(ctx context.Context, reg *Registry, m Matcher, ch *Change, exact, wild *EdgeGates) ([]Gate, error) {
	op := ApplicableTransition
	if ch.Create {
		op = ApplicableCreate
	}
	var out []Gate
	for _, e := range []*EdgeGates{exact, wild} {
		if e == nil || !e.Enabled {
			continue
		}
		for _, g := range e.Gates {
			if !g.Enabled || !applies(reg, g.Type, op) {
				continue
			}
			ok, err := whenMatches(ctx, m, g, ch)
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, g)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Gate) int {
		if a.Position != b.Position {
			return a.Position - b.Position
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	return out, nil
}

func applies(reg *Registry, typ, op string) bool {
	t, ok := reg.Get(typ)
	return !ok || slices.Contains(t.ApplicableOn(), op)
}

func whenMatches(ctx context.Context, m Matcher, g Gate, ch *Change) (bool, error) {
	if len(bytes.TrimSpace(g.WhenFilter)) == 0 || string(bytes.TrimSpace(g.WhenFilter)) == "null" {
		return true, nil
	}
	return m.Match(ctx, g.WhenFilter, ch.After)
}
