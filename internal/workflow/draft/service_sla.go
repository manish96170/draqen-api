package draft

import (
	"encoding/json"

	"github.com/google/uuid"
)

func (d *Doc) setPause(id uuid.UUID, on bool) {
	out := make([]uuid.UUID, 0, len(d.SLAPauseIDs)+1)
	for _, p := range d.SLAPauseIDs {
		if p != id {
			out = append(out, p)
		}
	}
	if on {
		out = append(out, id)
	}
	d.SLAPauseIDs = out
}

// statusSLAPause stores the toggle only; the entitlement and permission checks (RULE-7) belong to the HTTP layer and the write-through to publish.
func (d *Doc) statusSLAPause(raw []byte) error {
	var a struct {
		ID        uuid.UUID       `json:"id"`
		Enabled   *bool           `json:"enabled"`
		AppliesTo json.RawMessage `json:"applies_to"`
		ReasonKey json.RawMessage `json:"reason_key"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err
	}
	if a.Enabled == nil {
		return opErr(CodeArgsInvalid, "/args/enabled", "enabled is required")
	}
	if d.status(a.ID) < 0 {
		return opErr(CodeStatusNotFound, "/args/id", "status %s is not in the draft", a.ID)
	}
	if err := oneOf("/args/applies_to", a.AppliesTo, "resolution"); err != nil {
		return err
	}
	if err := oneOf("/args/reason_key", a.ReasonKey, "waiting_on_customer"); err != nil {
		return err
	}
	d.setPause(a.ID, *a.Enabled)
	return nil
}

func oneOf(path string, raw json.RawMessage, want string) error {
	if !present(raw) {
		return nil
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil || v != want {
		return opErr(CodeArgsInvalid, path, "only %q is supported", want)
	}
	return nil
}
