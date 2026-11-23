package testkit

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/authz"
)

func TestFakePlanTerms(t *testing.T) {
	var _ authz.Plan = &Plan{}
	if ts := (&Plan{}).Terms(); len(ts) != 1 || ts[0].Kind != authz.TermAll {
		t.Fatalf("%+v", ts)
	}
	if ts := (&Plan{Deny: true}).Terms(); len(ts) != 1 || ts[0].Kind != authz.TermNone {
		t.Fatalf("%+v", ts)
	}
}
