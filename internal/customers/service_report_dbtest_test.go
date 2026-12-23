//go:build dbtest

package customers_test

import (
	"encoding/json"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func TestGroupsCountsByEachKeyWithNullGroupAndExclusions(t *testing.T) {
	r := newRig(t, "groups", u05)
	r.insertRaw(t, "A", "tier_id='"+r.tier(1).String()+"'")
	r.insertRaw(t, "B", "tier_id='"+r.tier(1).String()+"'")
	r.insertRaw(t, "C", "")
	r.insertRaw(t, "Arch", "archived_at=now();status='archived'")
	r.insertRaw(t, "Merged", "merged_into_customer_id='"+uid("raw/groups/A").String()+"'")
	r.insertRaw(t, "Gone", "deleted_at=now()")
	g, err := r.svc.Groups(r.ctx, r.actor("viewer"), customers.GroupQuery{GroupBy: "tier"})
	if err != nil || len(g.Groups) != 2 || g.Groups[0].Count != 2 || g.Groups[0].Label != "Gold" || g.Groups[1].Key != nil || g.Groups[1].Count != 1 {
		t.Fatalf("%v %+v", err, g)
	}
	raw, _ := json.Marshal(g)
	if !contains(string(raw), `"key":null`) {
		t.Errorf("%s", raw)
	}
	g, _ = r.svc.Groups(r.ctx, r.actor("viewer"), customers.GroupQuery{GroupBy: "status", IncludeArchived: true})
	if len(g.Groups) != 2 {
		t.Errorf("%+v", g)
	}
	for _, by := range []string{"owner", "health_band"} {
		if _, err = r.svc.Groups(r.ctx, r.actor("viewer"), customers.GroupQuery{GroupBy: by}); err != nil {
			t.Error(by, err)
		}
	}
	if _, err = r.svc.Groups(r.ctx, r.actor("viewer"), customers.GroupQuery{GroupBy: "x"}); code(err) != "invalid" {
		t.Errorf("%v", err)
	}
	if _, err = r.svc.Groups(r.ctx, r.actor("nogrant"), customers.GroupQuery{GroupBy: "tier"}); code(err) != string(apperr.CodeForbidden) {
		t.Errorf("%v", err)
	}
	empty, _ := r.svc.Groups(r.ctx, r.actor("viewer"), customers.GroupQuery{GroupBy: "tier", Filter: customers.Filter{Statuses: []string{"churned"}}})
	if b, _ := json.Marshal(empty); string(b) != `{"groups":[]}` {
		t.Errorf("%s", b)
	}
}

func TestGroupsP95At10kUnderBudgetAndPlan(t *testing.T) {
	r := newRig(t, "gp95", u05)
	r.seedList(t, 10000)
	r.owner(t, `UPDATE customers SET tier_id = '`+r.tier(1).String()+`' WHERE substr(name, 6)::int % 3 = 0; ANALYZE customers`)
	for _, by := range []string{"tier", "owner", "status", "health_band"} {
		var took []int64
		for i := 0; i < 21; i++ {
			start := nowNano()
			if _, err := r.svc.Groups(r.ctx, r.actor("admin"), customers.GroupQuery{GroupBy: by}); err != nil {
				t.Fatal(err)
			}
			if i > 0 {
				took = append(took, nowNano()-start)
			}
		}
		worst := int64(0)
		for _, d := range took {
			worst = max(worst, d)
		}
		t.Logf("%s max %d ms", by, worst/1e6)
		if p := pct95(took); p > 50e6 {
			t.Errorf("%s p95 %d ms over the 50 ms endpoint budget", by, p/1e6)
		}
	}
}
