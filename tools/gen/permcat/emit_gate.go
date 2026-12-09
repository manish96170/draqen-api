package main

import "fmt"

// conditionalGate is the F00-U90 gate of one atom: Setting must be true unless the actor is an Owner and OwnerAlways is set.
type conditionalGate struct {
	Setting     string
	OwnerAlways bool
}

// defaultConditional lists the atoms with a conditional gate. The catalogue has no column for it (the setting gate column is the hard gate).
var defaultConditional = map[string]conditionalGate{
	"security.level.override": {Setting: "security.admins_see_all", OwnerAlways: true},
}

var conditionalGates = defaultConditional

// gateLiteral is the field text appended to an AtomInfo literal; empty for an atom without a conditional gate.
func gateLiteral(id string) string {
	g, ok := conditionalGates[id]
	if !ok {
		return ""
	}
	return fmt.Sprintf(", Conditional: authz.ConditionalGate{Setting: %q, OwnerAlways: %t}", g.Setting, g.OwnerAlways)
}

// validateConditional fails generation when a gated atom is missing from the catalogue (a rename must not silently drop the gate), has no
// setting key, or already carries a hard setting gate (two gates on one atom would be ambiguous).
func validateConditional(file string, c Catalog) error {
	byID := map[string]Atom{}
	for _, a := range c.Atoms {
		byID[a.ID] = a
	}
	for id, g := range conditionalGates {
		a, ok := byID[id]
		switch {
		case !ok:
			return &parseError{File: file, Line: 1, Msg: "conditional gate atom " + id + " is not in the catalogue"}
		case g.Setting == "":
			return &parseError{File: file, Line: a.Line, Msg: "conditional gate of " + id + " has no setting"}
		case a.SettingGate != "":
			return &parseError{File: file, Line: a.Line, Msg: "atom " + id + " has both a setting_gate and a conditional gate"}
		}
	}
	return nil
}
