package aws_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/translate"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	tr "github.com/manish96170/draqen-api/internal/translation/providers/aws"
)

func req(segs ...string) providers.Request {
	return providers.Request{Segments: segs, Source: "en", Target: "de", Markup: providers.MarkupPlain}
}

func TestTranslateOneCallPerSegment(t *testing.T) {
	s := newFake(echo)
	c := s
	a := newAdapter(t, c, nil)
	res, err := a.Translate(t.Context(), req("one", " ", "⟦p0⟧ two"))
	if err != nil || res.Errs != nil || res.Segments[0] != "[DE]one" || res.Segments[1] != " " || res.Segments[2] != "[DE]⟦p0⟧ two" ||
		res.BilledChars != 3+8 {
		t.Fatalf("%+v %v", res, err)
	}
	calls := s.seen()
	if len(calls) != 2 || calls[0].Op != "TranslateText" {
		t.Fatalf("%+v", calls)
	}
	for _, c := range calls {
		if c.Body["SourceLanguageCode"] != "en" || c.Body["TargetLanguageCode"] != "de" || c.Body["TerminologyNames"] != nil {
			t.Fatalf("%v", c.Body)
		}
	}
}

func TestTranslateAutoSourceReportsDetected(t *testing.T) {
	s := newFake(echo)
	c := s
	r := req("bonjour")
	r.Source = ""
	res, err := newAdapter(t, c, nil).Translate(t.Context(), r)
	if err != nil || res.Detected[0] != "fr" || s.seen()[0].Body["SourceLanguageCode"] != "auto" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestTranslateTerminologyNames(t *testing.T) {
	s := newFake(echo)
	c := s
	a := newAdapter(t, c, nil)
	r := req("x")
	r.NativeGlossaryID = "team-terms"
	if _, err := a.Translate(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	if names, _ := s.seen()[0].Body["TerminologyNames"].([]any); len(names) != 1 || names[0] != "team-terms" {
		t.Fatalf("%v", s.seen()[0].Body)
	}
	r.NativeGlossaryID = "bad name;"
	if _, err := a.Translate(t.Context(), r); !errors.Is(err, providers.ErrUnsupported) || len(s.seen()) != 1 {
		t.Fatal(err)
	}
}

func TestTranslateConcurrencyBounded(t *testing.T) {
	var cur, peak atomic.Int32
	api := newFake(func(c call) (any, error) {
		n := cur.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(15 * time.Millisecond)
		cur.Add(-1)
		out := "t:" + c.Body["Text"].(string)
		return &translate.TranslateTextOutput{TranslatedText: &out}, nil
	})
	a := newAdapter(t, api, func(c *tr.Config) { c.Concurrency = 3 })
	segs := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	res, err := a.Translate(t.Context(), req(segs...))
	if err != nil || peak.Load() != 3 {
		t.Fatalf("peak %d err %v", peak.Load(), err)
	}
	for i, s := range segs {
		if res.Segments[i] != "t:"+s {
			t.Fatalf("segment %d out of order: %q", i, res.Segments[i])
		}
	}
}

func TestTranslatePartialFailureKeepsClasses(t *testing.T) {
	api := newFake(func(c call) (any, error) {
		if c.Body["Text"] == "bad" {
			return &translate.TranslateTextOutput{}, nil
		}
		out := "ok"
		return &translate.TranslateTextOutput{TranslatedText: &out}, nil
	})
	res, err := newAdapter(t, api, nil).Translate(t.Context(), req("a", "bad", "c"))
	if err != nil || res.Errs[0] != nil || !errors.Is(res.Errs[1], providers.ErrBadResponse) || res.Errs[2] != nil || res.BilledChars != 2 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestTranslateLimitsNoCall(t *testing.T) {
	s := newFake(echo)
	c := s
	a := newAdapter(t, c, func(c *tr.Config) { c.MaxChars, c.MaxSegs = 10, 2 })
	for _, segs := range [][]string{{"a", "b", "c"}, {strings.Repeat("é", 11)}, {"123456", "123456"}} {
		if _, err := a.Translate(t.Context(), req(segs...)); !errors.Is(err, providers.ErrTooLarge) {
			t.Fatalf("%q: %v", segs, err)
		}
	}
	if _, err := a.Translate(t.Context(), req(strings.Repeat("é", 10))); err != nil || len(s.seen()) != 1 {
		t.Fatal(err)
	}
}

func TestTranslateAllBlankAndBadLangNoCall(t *testing.T) {
	s := newFake(echo)
	c := s
	a := newAdapter(t, c, nil)
	if res, err := a.Translate(t.Context(), req("", " ")); err != nil || res.BilledChars != 0 {
		t.Fatal(err)
	}
	r := req("x")
	r.Target = "d e"
	if _, err := a.Translate(t.Context(), r); !errors.Is(err, providers.ErrBadLang) || len(s.seen()) != 0 {
		t.Fatal(err)
	}
}

func TestTranslateContextCancelFailsBatch(t *testing.T) {
	started := make(chan struct{}, 1)
	api := newFake(func(c call) (any, error) {
		started <- struct{}{}
		<-c.Ctx.Done()
		return nil, c.Ctx.Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	go func() { <-started; cancel() }()
	_, err := newAdapter(t, api, func(c *tr.Config) { c.Concurrency = 1 }).Translate(ctx, req("a", "b", "c"))
	if !errors.Is(err, context.Canceled) || providers.Classify(err) != providers.ClassCanceled {
		t.Fatalf("%v", err)
	}
}

func TestTranslateCallTimeoutIsTransientPerSegment(t *testing.T) {
	api := newFake(func(c call) (any, error) {
		<-c.Ctx.Done()
		return nil, c.Ctx.Err()
	})
	res, err := newAdapter(t, api, func(c *tr.Config) { c.Timeout = 20 * time.Millisecond }).Translate(t.Context(), req("a"))
	if err != nil || providers.Classify(res.Errs[0]) != providers.ClassTransient || !errors.Is(res.Errs[0], context.DeadlineExceeded) {
		t.Fatalf("%+v %v", res, err)
	}
}
