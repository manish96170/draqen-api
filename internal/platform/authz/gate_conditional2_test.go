package authz_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/gen/permcat"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestGeneratedCatalogueCarriesTheGate(t *testing.T) {
	info, ok := permcat.Registry{}.Info(ovr)
	if !ok || info.Conditional != ovrGate || info.SettingGate != "" {
		t.Fatalf("%+v %v", info, ok)
	}
	for _, a := range []string{"issue.read", "role.manage", "rule.manage.team"} {
		if i, _ := (permcat.Registry{}).Info(a); i.Conditional != (authz.ConditionalGate{}) {
			t.Errorf("%s must have no conditional gate: %+v", a, i.Conditional)
		}
	}
}

func TestConditionalGateOnGeneratedCatalogue(t *testing.T) {
	for _, c := range gateCases() {
		if c.gate == (authz.ConditionalGate{}) || c.noGrant || c.suspended || c.mt != "" || c.name == "owner flag but OwnerAlways unset, off" {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			w, act := c.world()
			e := newEngine(t, w, clock.Fake(t0), func(d *authz.Deps) { d.Registry = permcat.Registry{} })
			d, err := e.Can(txCtx(user, epA), act, ovr, authz.Scope{})
			if err != nil || d.Allow != c.allow || d.Reason != c.reason || d.OwnerException != c.exception {
				t.Fatalf("%+v %v", d, err)
			}
		})
	}
}

func TestOwnerFlagDefaultsToNoException(t *testing.T) {
	if (authz.ActorSnapshot{}).IsOwner {
		t.Fatal("zero snapshot is not an owner")
	}
	if (authz.Decision{}).OwnerException {
		t.Fatal("zero decision has no exception")
	}
}
