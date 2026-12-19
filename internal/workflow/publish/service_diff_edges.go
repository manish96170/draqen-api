package publish

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

func diffTransitions(p *Plan, live, next draft.Doc) {
	lm := map[uuid.UUID]draft.Transition{}
	for _, t := range live.Transitions {
		lm[t.ID] = t
	}
	nm := map[uuid.UUID]bool{}
	for _, t := range next.Transitions {
		nm[t.ID] = true
		o, ok := lm[t.ID]
		switch {
		case !ok:
			p.TransAdded = append(p.TransAdded, t)
		default:
			if !eqEdge(o, t) {
				p.TransUpdated = append(p.TransUpdated, t)
			}
			if !eqACL(o.ACL, t.ACL) {
				p.ACLReplaced = append(p.ACLReplaced, t)
			}
		}
	}
	for _, t := range live.Transitions {
		if !nm[t.ID] {
			p.TransRemoved = append(p.TransRemoved, t)
		}
	}
}

func eqEdge(a, b draft.Transition) bool {
	return eqPtr(a.FromStatusID, b.FromStatusID) && a.ToStatusID == b.ToStatusID && eqMap(a.NameI18n, b.NameI18n) &&
		a.IsEnabled == b.IsEnabled && a.AccessMode == b.AccessMode && a.SortKey == b.SortKey
}

func aclKey(s draft.Subject) string {
	k := s.SubjectType + "|" + s.MemberType + "|" + s.Effect
	if s.RoleID != nil {
		k += "|r" + s.RoleID.String()
	}
	if s.GroupID != nil {
		k += "|g" + s.GroupID.String()
	}
	return k
}

func eqACL(a, b []draft.Subject) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, s := range a {
		seen[aclKey(s)]++
	}
	for _, s := range b {
		seen[aclKey(s)]--
	}
	for _, n := range seen {
		if n != 0 {
			return false
		}
	}
	return true
}

// diffGates compares gates by id. A gate whose transition changed is removed and added again: the column is not updatable.
func diffGates(p *Plan, live, next draft.Doc) {
	lm := map[uuid.UUID]draft.Gate{}
	for _, t := range live.Transitions {
		for _, g := range t.Gates {
			lm[g.ID] = g
		}
	}
	nm := map[uuid.UUID]bool{}
	for _, t := range next.Transitions {
		for _, g := range t.Gates {
			nm[g.ID] = true
			o, ok := lm[g.ID]
			switch {
			case !ok:
				p.GatesAdded = append(p.GatesAdded, g)
			case o.TransitionID != g.TransitionID:
				p.GatesRemoved = append(p.GatesRemoved, o)
				p.GatesAdded = append(p.GatesAdded, g)
			case !eqGate(o, g):
				p.GatesUpdated = append(p.GatesUpdated, g)
			}
		}
	}
	for _, t := range live.Transitions {
		for _, g := range t.Gates {
			if !nm[g.ID] {
				p.GatesRemoved = append(p.GatesRemoved, g)
			}
		}
	}
}

func eqGate(a, b draft.Gate) bool {
	return a.GateType == b.GateType && eqJSON(a.Config, b.Config) && a.ConfigSchemaVersion == b.ConfigSchemaVersion &&
		eqJSON(a.WhenFilter, b.WhenFilter) && eqMap(a.MessageI18n, b.MessageI18n) && a.Position == b.Position && a.IsEnabled == b.IsEnabled
}
