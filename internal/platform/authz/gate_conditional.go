package authz

// ConditionalGate (F00-U90) is the additive second setting gate of an atom. The atom is available while the workspace setting Setting is
// true; with OwnerAlways an Owner (ActorSnapshot.IsOwner) keeps it when the setting is off. The zero value (empty Setting) is no gate, so
// a Catalog that does not know the field behaves as before, and an Owner flag the loader does not set never grants the exception.
type ConditionalGate struct {
	Setting     string
	OwnerAlways bool
}

// conditional is step 2c, after the hard setting gate (2b): it never allows anything by itself, it only lets the resolution continue.
// A denial reads setting_disabled and is not audited (an expected state, not a probe); the setting read failing is an error.
func (r *run) conditional() (Decision, bool, error) {
	g := r.info.Conditional
	if g.Setting == "" {
		return Decision{}, false, nil
	}
	r.step("2c.conditional_gate")
	on, err := r.settingOn(g.Setting)
	if err != nil {
		return Decision{}, true, err
	}
	if on {
		return Decision{}, false, nil
	}
	if g.OwnerAlways && r.as.ownerFlag() {
		r.ownerExc = true
		return Decision{}, false, nil
	}
	r.condDenied = true
	d := r.deny("setting_disabled")
	d.Setting = g.Setting
	return d, true, nil
}
