package draft

import (
	"encoding/json"

	"github.com/google/uuid"
)

func validAccess(m string) bool { return m == "everyone" || m == "restricted" }

// checkEdge validates the endpoints of an edge: both exist in the draft, a wildcard has no from, and an edge never loops.
func (d *Doc) checkEdge(from *uuid.UUID, to uuid.UUID) error {
	if d.status(to) < 0 {
		return opErr(CodeStatusNotFound, "/args/to_status_id", "status %s is not in the draft", to)
	}
	if from == nil {
		return nil
	}
	if d.status(*from) < 0 {
		return opErr(CodeStatusNotFound, "/args/from_status_id", "status %s is not in the draft", *from)
	}
	if *from == to {
		return opErr(CodeEdgeInvalid, "/args/to_status_id", "a transition needs two different statuses")
	}
	return nil
}

func (d *Doc) transitionUpsert(raw []byte, env Env) error {
	var a struct {
		ID           *uuid.UUID        `json:"id"`
		FromStatusID json.RawMessage   `json:"from_status_id"`
		ToStatusID   uuid.UUID         `json:"to_status_id"`
		NameI18n     map[string]string `json:"name_i18n"`
		IsEnabled    *bool             `json:"is_enabled"`
		AccessMode   *string           `json:"access_mode"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err
	}
	from, err := fromArg(a.FromStatusID)
	if err != nil {
		return err
	}
	if err := d.checkEdge(from, a.ToStatusID); err != nil {
		return err
	}
	if err := checkI18n("/args/name_i18n", a.NameI18n, false); err != nil {
		return err
	}
	if a.AccessMode != nil && !validAccess(*a.AccessMode) {
		return opErr(CodeArgsInvalid, "/args/access_mode", "access_mode is everyone or restricted")
	}
	i, err := d.locateEdge(a.ID, from, a.ToStatusID)
	if err != nil {
		return err
	}
	if i < 0 {
		d.Transitions = append(d.Transitions, d.newEdge(a.ID, from, a.ToStatusID, env))
		i = len(d.Transitions) - 1
	}
	t := &d.Transitions[i]
	if len(a.NameI18n) > 0 {
		t.NameI18n = a.NameI18n
	}
	if a.IsEnabled != nil {
		t.IsEnabled = *a.IsEnabled
	}
	if a.AccessMode != nil {
		t.AccessMode = *a.AccessMode
	}
	return nil
}

func fromArg(raw json.RawMessage) (*uuid.UUID, error) {
	if !present(raw) {
		return nil, opErr(CodeArgsInvalid, "/args/from_status_id", "from_status_id is required (null is the wildcard edge)")
	}
	if isNull(raw) {
		return nil, nil
	}
	var id uuid.UUID
	if err := json.Unmarshal(raw, &id); err != nil {
		return nil, opErr(CodeArgsInvalid, "/args/from_status_id", "%v", err)
	}
	return &id, nil
}

// locateEdge finds the edge an upsert addresses: by id when sent (it must then name the same endpoints), else by endpoints.
func (d *Doc) locateEdge(id *uuid.UUID, from *uuid.UUID, to uuid.UUID) (int, error) {
	byEdge := d.edge(from, to)
	if id == nil {
		return byEdge, nil
	}
	if i := d.transition(*id); i >= 0 {
		if !sameID(d.Transitions[i].FromStatusID, from) || d.Transitions[i].ToStatusID != to {
			return -1, opErr(CodeIDInUse, "/args/id", "id %s is already used by another transition", *id)
		}
		return i, nil
	}
	if byEdge >= 0 {
		return -1, opErr(CodeEdgeDuplicate, "/args", "the transition already exists under another id")
	}
	return -1, nil
}

func (d *Doc) newEdge(id *uuid.UUID, from *uuid.UUID, to uuid.UUID, env Env) Transition {
	nid := env.id()
	if id != nil {
		nid = *id
	}
	return Transition{ID: nid, FromStatusID: from, ToStatusID: to, IsEnabled: true, AccessMode: "everyone", SortKey: d.nextEdgeKey(), ACL: []Subject{}, Gates: []Gate{}}
}

func (d *Doc) nextEdgeKey() string {
	k, err := keyAfter(d.lastTransitionKey(), "")
	if err != nil {
		return d.lastTransitionKey() + "V"
	}
	return k
}

func (d *Doc) transitionRemove(raw []byte) error {
	var a struct {
		ID uuid.UUID `json:"id"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err
	}
	i := d.transition(a.ID)
	if i < 0 {
		return nil
	}
	d.Transitions = append(d.Transitions[:i], d.Transitions[i+1:]...)
	return nil
}
