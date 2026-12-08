package providers_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

func TestPrivacyMatrix(t *testing.T) {
	cases := []struct {
		class        providers.DataClass
		external     bool // workspace allows external providers
		local, allow bool
	}{
		{providers.DataStandard, true, true, true},
		{providers.DataStandard, true, false, true},
		{providers.DataStandard, false, true, true},
		{providers.DataStandard, false, false, false},
		{providers.DataSensitive, true, true, true},
		{providers.DataSensitive, true, false, false},
		{providers.DataSensitive, false, true, true},
		{providers.DataSensitive, false, false, false},
		{providers.DataForbidden, true, true, false},
		{providers.DataForbidden, true, false, false},
		{providers.DataForbidden, false, true, false},
		{providers.DataForbidden, false, false, false},
	}
	for _, c := range cases {
		got := providers.Policy{ExternalAllowed: c.external}.Allowed(c.class, c.local)
		if got != c.allow {
			t.Errorf("class=%d external=%v local=%v: got %v want %v", c.class, c.external, c.local, got, c.allow)
		}
	}
}

func TestPrivacyFilterSplitsAndReportsIndexOnly(t *testing.T) {
	cls := []providers.DataClass{providers.DataStandard, providers.DataSensitive, providers.DataForbidden}
	ok, blocked := providers.Policy{ExternalAllowed: true}.Filter([]int{0, 1, 2, 3}, cls, false)
	if !reflect.DeepEqual(ok, []int{0, 3}) {
		t.Fatalf("ok %v (index past classes is standard)", ok)
	}
	want := []providers.Blocked{{Index: 1, Class: providers.DataSensitive}, {Index: 2, Class: providers.DataForbidden}}
	if !reflect.DeepEqual(blocked, want) {
		t.Fatalf("blocked %v", blocked)
	}
}

func TestPrivacyBlockedErrorClass(t *testing.T) {
	if providers.Classify(providers.ErrPrivacyBlocked) == providers.ClassNone {
		t.Fatal("blocked is an error")
	}
	if !errors.Is(providers.ErrPrivacyBlocked, providers.ErrPrivacyBlocked) {
		t.Fatal("sentinel")
	}
}
