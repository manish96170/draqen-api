package draft

import "github.com/google/uuid"

func (d *Doc) statusRemove(raw []byte, env Env) error {
	var a struct {
		ID     uuid.UUID  `json:"id"`
		PlanID *uuid.UUID `json:"plan_id"`
	}
	if err := decodeArgs(raw, &a); err != nil {
		return err
	}
	i := d.status(a.ID)
	if i < 0 {
		return nil // already gone: a retried remove converges
	}
	if d.Statuses[i].IsDefault {
		return opErr(CodeRemoveDefault, "/args/id", "swap the default status first (RULE-32)")
	}
	published := env.Published[a.ID]
	if published {
		if a.PlanID == nil || env.PlanOK == nil || !env.PlanOK(*a.PlanID, a.ID) {
			return opErr(CodeRemoveNeedsPlan, "/args/plan_id", "a published status needs a completed deletion plan")
		}
		d.Deletions = append(d.Deletions, Deletion{StatusID: a.ID, PlanID: *a.PlanID})
	}
	d.Statuses = append(d.Statuses[:i], d.Statuses[i+1:]...)
	d.dropEdgesOf(a.ID)
	d.setPause(a.ID, false)
	return nil
}

// dropEdgesOf removes every edge that touches the status (RULE-36).
func (d *Doc) dropEdgesOf(id uuid.UUID) {
	out := d.Transitions[:0]
	for _, t := range d.Transitions {
		if t.ToStatusID == id || (t.FromStatusID != nil && *t.FromStatusID == id) {
			continue
		}
		out = append(out, t)
	}
	d.Transitions = out
}
