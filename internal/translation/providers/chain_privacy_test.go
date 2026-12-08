package providers_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/fake"
)

func TestChainPrivacyBlocksExternalAndReports(t *testing.T) {
	ext := fake.New(providers.KindGoogle, false)
	ch, _ := chainOf(t, cfg0, spec{"ext", 1, ext})
	i := in("secret")
	i.Policy.ExternalAllowed = false
	res, err := ch.Translate(context.Background(), i)
	if !errors.Is(err, providers.ErrPrivacyBlocked) || !errors.Is(res.Errs[0], providers.ErrPrivacyBlocked) {
		t.Fatalf("%v %v", err, res.Errs)
	}
	if ext.Calls() != 0 || res.Attempts[0].Skip != providers.SkipPrivacy {
		t.Fatalf("blocked text must never be sent: calls=%d %+v", ext.Calls(), res.Attempts)
	}
}

func TestChainPrivacyFallsToLocalProvider(t *testing.T) {
	ext, loc := fake.New(providers.KindGoogle, false), fake.New(providers.KindLibreTranslate, true)
	ch, _ := chainOf(t, cfg0, spec{"ext", 1, ext}, spec{"loc", 2, loc})
	i := in("a")
	i.Policy.ExternalAllowed = false
	res, err := ch.Translate(context.Background(), i)
	if err != nil || res.Served[0] != "loc" || ext.Calls() != 0 {
		t.Fatalf("%v %v ext=%d", err, res.Served, ext.Calls())
	}
}

func TestChainPrivacyPerSegmentClasses(t *testing.T) {
	ext, loc := fake.New(providers.KindGoogle, false), fake.New(providers.KindLibreTranslate, true)
	ch, _ := chainOf(t, cfg0, spec{"ext", 1, ext}, spec{"loc", 2, loc})
	i := in("std", "sens", "forb")
	i.Classes = []providers.DataClass{providers.DataStandard, providers.DataSensitive, providers.DataForbidden}
	res, err := ch.Translate(context.Background(), i)
	if !errors.Is(err, providers.ErrPartial) {
		t.Fatal(err)
	}
	if res.Served[0] != "ext" || res.Served[1] != "loc" || !errors.Is(res.Errs[2], providers.ErrPrivacyBlocked) {
		t.Fatalf("%v %v", res.Served, res.Errs)
	}
	for _, s := range append(ext.Seen(), loc.Seen()...) {
		for _, x := range s {
			if x == "forb" {
				t.Fatal("forbidden segment was sent")
			}
		}
	}
	if s := ext.Seen(); len(s) != 1 || len(s[0]) != 1 {
		t.Fatalf("external provider only gets the standard segment: %v", s)
	}
}

func TestChainPrivacyBlockedStaysIfLocalFails(t *testing.T) {
	loc := fake.Failing(providers.KindLibreTranslate, providers.ErrTransient)
	loc.Local = true
	ch, _ := chainOf(t, cfg0, spec{"ext", 1, fake.New(providers.KindGoogle, false)}, spec{"loc", 2, loc})
	i := in("a")
	i.Policy.ExternalAllowed = false
	_, err := ch.Translate(context.Background(), i)
	if !errors.Is(err, providers.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestChainForbiddenReportedEvenWithNoProvider(t *testing.T) {
	ch, _ := chainOf(t, cfg0)
	i := in("a")
	i.Classes = []providers.DataClass{providers.DataForbidden}
	if _, err := ch.Translate(context.Background(), i); !errors.Is(err, providers.ErrPrivacyBlocked) {
		t.Fatal(err)
	}
}
