package translation_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/translation"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

func TestNewServiceNeedsItsCollaborators(t *testing.T) {
	if _, err := translation.NewService(translation.Deps{}); err == nil {
		t.Fatal("empty deps")
	}
	r := newRig(t, nil)
	if d := r.svc.Detect(english); d.Lang != "en" {
		t.Fatalf("Detect %+v", d)
	}
}

func TestFailureCodes(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code string
	}{{"quota", providers.ErrQuota, "quota"}, {"timeout", fmt.Errorf("slow: %w", context.DeadlineExceeded), "timeout"}, {"other", errors.New("boom"), "provider_error"}}
	for _, c := range cases {
		p := newSpy(providers.KindGoogle)
		p.fn = func(string) (string, error) { return "", c.err }
		r := newRig(t, nil, refOf(t, "p1", p))
		if _, err := r.svc.TranslateDoc(ctx, skActor, docIn("en", "Hello there friend")); !errors.Is(err, translation.ErrProviderUnavail) {
			t.Fatalf("%s: %v", c.name, err)
		}
		if r.ev.bad[0].ErrorCode != c.code {
			t.Fatalf("%s: code %q", c.name, r.ev.bad[0].ErrorCode)
		}
	}
}

func TestOversizedSegmentMovesToProviderWithRoom(t *testing.T) {
	small, big := newSpy(providers.KindGoogle), newSpy(providers.KindDeepL)
	small.maxChars = 10
	r := newRig(t, nil, refOf(t, "small", small), refOf(t, "big", big))
	res := mustDoc(t, r, docIn("en", "This text is longer than ten"))
	if res.Provider != "big" || small.calls() != 0 {
		t.Fatalf("provider %q small calls %d", res.Provider, small.calls())
	}
}

func TestNoProvidersAndSettingsErrors(t *testing.T) {
	r := newRig(t, nil)
	if _, err := r.svc.TranslateDoc(ctx, skActor, docIn("en", "Hello there")); !errors.Is(err, translation.ErrProviderUnavail) {
		t.Fatalf("no providers: %v", err)
	}
	r.ws.err = errors.New("db down")
	if _, err := r.svc.TranslateDoc(ctx, skActor, docIn("en", "Hello there")); err == nil {
		t.Fatalf("settings error: %v", err)
	}
	r.prov.err = errors.New("db down")
	r.ws.err = nil
	if _, err := r.svc.TranslateDoc(ctx, skActor, docIn("en", "Hello there")); err == nil {
		t.Fatal("providers error")
	}
	if _, err := r.svc.TranslateDoc(ctx, reqctx.Actor{}, docIn("en", "Hello there")); !errors.Is(err, translation.ErrBadInput) {
		t.Fatalf("an actor without a workspace: %v", err)
	}
	if _, err := r.svc.TranslateTarget(ctx, skActor, translation.TargetInput{Kind: "comment", ID: uuid.Nil, TargetLang: "es"}); !errors.Is(err, translation.ErrBadInput) {
		t.Fatalf("nil id: %v", err)
	}
}

func TestDocWithOnlyProtectedContentCallsNoProvider(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	res := mustDoc(t, r, docIn("en", "https://example.com/a/b", "@someone"))
	if p.calls() != 0 || res.Provider != "" || res.BilledChars != 0 || res.CacheHit {
		t.Fatalf("calls %d %+v", p.calls(), res)
	}
}

func TestReusedRequestIDDoesNotCountTwice(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	r.ws.set.CacheIdleDays = 0
	in := docIn("en", "Hello there friend")
	mustDoc(t, r, in)
	mustDoc(t, r, in)
	if u := r.led.Usage(wsA, month, "p1"); u.Requests != 1 {
		t.Fatalf("the ledger applies a request id once: %+v", u)
	}
}

func TestTargetIDDefaultsToTheRequestID(t *testing.T) {
	r := newRig(t, nil, refOf(t, "p1", newSpy(providers.KindGoogle)))
	if _, err := r.svc.TestText(ctx, skActor, translation.TestInput{Text: "Hello there friend", TargetLang: "es", SourceLang: "en", RequestID: "req-9"}); err != nil {
		t.Fatal(err)
	}
	if e := r.ev.done[0]; e.TargetID != "req-9" || e.TargetType != "reply_preview" {
		t.Fatalf("%+v", e)
	}
	in := docIn("en", "Hello there friend")
	in.TargetID = ""
	mustDoc(t, r, in)
	if e := r.ev.done[1]; e.TargetID != in.RequestID {
		t.Fatalf("%+v", e)
	}
}
