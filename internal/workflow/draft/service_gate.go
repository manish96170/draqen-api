package draft

import (
	"encoding/json"

	"github.com/google/uuid"
)

func (d *Doc) findGate(id uuid.UUID) (ti, gi int) {
	for i := range d.Transitions {
		for j := range d.Transitions[i].Gates {
			if d.Transitions[i].Gates[j].ID == id {
				return i, j
			}
		}
	}
	return -1, -1
}

type gateArgs struct {
	ID           *uuid.UUID        `json:"id"`
	TransitionID uuid.UUID         `json:"transition_id"`
	GateType     string            `json:"gate_type"`
	Config       json.RawMessage   `json:"config"`
	WhenFilter   json.RawMessage   `json:"when_filter"`
	MessageI18n  map[string]string `json:"message_i18n"`
	Position     *int              `json:"position"`
	IsEnabled    *bool             `json:"is_enabled"`
}

// matchGate finds the gate a replayed no-id upsert means: same type on the transition and, when a position is sent, the same position, else the
// same config. Gates have no other natural key (03 3.5), so identical type+config on one transition is one gate.
func matchGate(t *Transition, a gateArgs) int {
	for i, g := range t.Gates {
		if g.GateType != a.GateType {
			continue
		}
		if a.Position != nil && g.Position == *a.Position || a.Position == nil && sameJSON(g.Config, a.Config) {
			return i
		}
	}
	return -1
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	p, _ := json.Marshal(x)
	q, _ := json.Marshal(y)
	return string(p) == string(q)
}

func (d *Doc) gateUpsert(raw []byte, env Env) error {
	var a gateArgs
	if err := decodeArgs(raw, &a); err != nil {
		return err
	}
	ti := d.transition(a.TransitionID)
	if ti < 0 {
		return opErr(CodeTransitionNotFound, "/args/transition_id", "transition %s is not in the draft", a.TransitionID)
	}
	if a.GateType == "" {
		return opErr(CodeArgsInvalid, "/args/gate_type", "gate_type is required")
	}
	if !isObject(a.Config) {
		return opErr(CodeArgsInvalid, "/args/config", "config is a JSON object")
	}
	if err := checkI18n("/args/message_i18n", a.MessageI18n, false); err != nil {
		return err
	}
	if present(a.WhenFilter) && !isNull(a.WhenFilter) && !isObject(a.WhenFilter) {
		return opErr(CodeArgsInvalid, "/args/when_filter", "when_filter is a JSON object or null")
	}
	t := &d.Transitions[ti]
	g, gi, err := d.gateTarget(a.ID, t, env, a)
	if err != nil {
		return err
	}
	g.TransitionID, g.GateType, g.Config, g.ConfigSchemaVersion = t.ID, a.GateType, a.Config, env.schema(a.GateType)
	if present(a.WhenFilter) {
		g.WhenFilter = nil
		if !isNull(a.WhenFilter) {
			g.WhenFilter = a.WhenFilter
		}
	}
	if len(a.MessageI18n) > 0 {
		g.MessageI18n = a.MessageI18n
	}
	if a.Position != nil {
		g.Position = *a.Position
	}
	if a.IsEnabled != nil {
		g.IsEnabled = *a.IsEnabled
	}
	if gi < 0 {
		t.Gates = append(t.Gates, g)
	} else {
		t.Gates[gi] = g
	}
	return nil
}

// gateTarget returns the gate to modify (a copy) and its index in t, -1 for a new gate.
func (d *Doc) gateTarget(id *uuid.UUID, t *Transition, env Env, a gateArgs) (Gate, int, error) {
	if id != nil {
		if ti, gi := d.findGate(*id); ti >= 0 {
			if d.Transitions[ti].ID != t.ID {
				return Gate{}, 0, opErr(CodeIDInUse, "/args/id", "id %s is already used by a gate of another transition", *id)
			}
			return t.Gates[gi], gi, nil
		}
	}
	if id == nil {
		if gi := matchGate(t, a); gi >= 0 {
			return t.Gates[gi], gi, nil
		}
	}
	nid, pos := env.id(), 0
	if id != nil {
		nid = *id
	}
	for _, o := range t.Gates {
		if o.Position >= pos {
			pos = o.Position + 1
		}
	}
	return Gate{ID: nid, IsEnabled: true, Position: pos}, -1, nil
}

func isObject(raw json.RawMessage) bool {
	var m map[string]json.RawMessage
	return len(raw) > 0 && json.Unmarshal(raw, &m) == nil && m != nil
}

func (d *Doc) gateRemove(raw []byte) error {
	var a struct {
		ID uuid.UUID `json:"id"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err
	}
	ti, gi := d.findGate(a.ID)
	if ti < 0 {
		return nil
	}
	g := d.Transitions[ti].Gates
	d.Transitions[ti].Gates = append(g[:gi], g[gi+1:]...)
	return nil
}
