package validate

import "github.com/manish96170/draqen-api/internal/workflow/draft"

// checkGates is RULE-27. Without a GateChecker every gate fails closed as an unknown type.
func checkGates(c *collector, d draft.Doc, f Facts) {
	for i, t := range d.Transitions {
		for j, g := range t.Gates {
			p := "/transitions/" + itoa(i) + "/gates/" + itoa(j)
			if g.TransitionID != t.ID {
				c.internal("gate %s of transition %s names transition %s", g.ID, t.ID, g.TransitionID)
			}
			code := CodeGateUnknownType
			if f.Gates != nil {
				code = f.Gates.ValidateConfig(g.GateType, g.Config, f.HasEntitlement)
			}
			switch code {
			case "":
			case CodeGateUnknownType:
				c.err(code, p+"/gate_type", map[string]any{"gate_type": g.GateType})
			case CodeGateEntitlement:
				c.err(code, p, map[string]any{"gate_type": g.GateType})
			default:
				c.err(code, p+"/config", map[string]any{"gate_type": g.GateType})
			}
		}
	}
}
