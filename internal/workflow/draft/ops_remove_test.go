package draft_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

func TestStatusRemove(t *testing.T) {
	d := base(t)
	d = mustApply(t, d, op("status.add", m{"id": id(5), "name_i18n": m{"en": "x"}, "category": "started"}))
	d = mustApply(t, d, op("transition.upsert", m{"from_status_id": id(2), "to_status_id": id(5)}))
	d = mustApply(t, d, op("status.set_sla_pause", m{"id": id(5), "enabled": true}))
	wantCode(t, d, op("status.remove", m{"id": id(1)}), draft.CodeRemoveDefault)
	d = mustApply(t, d, op("status.remove", m{"id": id(5)}))
	if len(d.Statuses) != 4 || len(d.Transitions) != 0 || len(d.SLAPauseIDs) != 0 || len(d.Deletions) != 0 {
		t.Fatalf("cascade: %+v", d)
	}
	mustApply(t, d, op("status.remove", m{"id": id(5)})) // idempotent: already gone

	e := draft.Env{Published: map[uuid.UUID]bool{id(2): true}, PlanOK: func(p, s uuid.UUID) bool { return p == id(50) && s == id(2) }}
	if _, err := draft.Apply(d, op("status.remove", m{"id": id(2)}), e); err == nil {
		t.Fatal("a published status needs a plan")
	}
	if _, err := draft.Apply(d, op("status.remove", m{"id": id(2), "plan_id": id(51)}), e); err == nil {
		t.Fatal("a wrong plan must fail")
	}
	out, err := draft.Apply(d, op("status.remove", m{"id": id(2), "plan_id": id(50)}), e)
	if err != nil || len(out.Deletions) != 1 || out.Deletions[0].PlanID != id(50) || len(out.Statuses) != 3 {
		t.Fatalf("%v %+v", err, out.Deletions)
	}
	again, err := draft.Apply(out, op("status.remove", m{"id": id(2), "plan_id": id(50)}), e)
	if err != nil || len(again.Deletions) != 1 {
		t.Fatal("remove must be idempotent")
	}
}
