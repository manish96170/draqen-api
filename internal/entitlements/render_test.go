package entitlements_test

import (
	"encoding/json"
	"testing"

	"github.com/manish96170/draqen-api/internal/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	pe "github.com/manish96170/draqen-api/internal/platform/entitlements"
)

func TestRenderedStatusThroughPolicy(t *testing.T) {
	override := denial(t, func(sn *pe.Snapshot) { sn.Overrides = []pe.Override{{Key: "sla", Value: raw("false")}} }, "sla")
	licence := denial(t, func(sn *pe.Snapshot) {
		sn.PlanKey, sn.License = "plus", map[string]json.RawMessage{"docs.collab": raw("true"), "sla": raw("false")}
	}, "sla")
	plain := denial(t, func(*pe.Snapshot) {}, "sla")
	for _, c := range []struct {
		name string
		e    *entitlements.EntitlementError
		cfg  int
		want int
	}{
		{"plan denial, 402", plain, 402, 402}, {"override, 402", override, 402, 403}, {"licence, 402", licence, 402, 403},
		{"plan denial, 403", plain, 403, 403}, {"override, 403", override, 403, 403}, {"licence, 403", licence, 403, 403},
	} {
		got, _ := apperr.Policy{EntitlementStatus: c.cfg}.Render(c.e.AppError(c.cfg), "req", "en")
		if got != c.want {
			t.Errorf("%s: rendered %d, want %d", c.name, got, c.want)
		}
	}
	if licence.BlockedBy != "licence" {
		t.Fatalf("licence denial BlockedBy = %q", licence.BlockedBy)
	}
}
