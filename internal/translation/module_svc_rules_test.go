package translation_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/translation"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

const english = "Please reset my password because I cannot log in to the dashboard since yesterday morning and nothing works"

func TestSourceResolutionOrder(t *testing.T) {
	cases := []struct {
		name, req, content, text, detects string
		detect                            bool
		want                              string
	}{
		{"request wins", "fr", "de", english, "ja", true, "fr"},
		{"content next", "", "de", english, "ja", true, "de"},
		{"local detector", "", "", english, "ja", true, "en"},
		{"provider detect", "", "", "Hola", "ja", true, "ja"},
		{"detect switched off", "", "", "Hola", "ja", false, ""},
		{"provider cannot detect", "", "", "Hola", "", true, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := newSpy(providers.KindGoogle)
			p.detects = c.detects
			r := newRig(t, nil, refOf(t, "p1", p))
			r.ws.set.DetectLanguage = c.detect
			r.loader.c = translation.Content{Text: c.text, SourceLang: c.content, Version: 1}
			res, err := r.svc.TranslateTarget(ctx, skActor, translation.TargetInput{Kind: "comment", ID: uuid.New(), SourceLang: c.req, TargetLang: "es"})
			if err != nil {
				t.Fatal(err)
			}
			if p.lastSource() != c.want || res.SourceLang != c.want || res.Text == "" {
				t.Fatalf("provider saw %q result %q (%q)", p.lastSource(), res.SourceLang, res.Text)
			}
		})
	}
}

func TestSameLanguageComparesBaseAndCallsNothing(t *testing.T) {
	for _, src := range []string{"pt-BR", "pt", "PT_br"} {
		p := newSpy(providers.KindGoogle)
		r := newRig(t, nil, refOf(t, "p1", p))
		r.ws.langs["pt"] = true
		in := docIn(src, "Olá mundo")
		in.TargetLang = "pt"
		if _, err := r.svc.TranslateDoc(ctx, skActor, in); !errors.Is(err, translation.ErrSameLanguage) {
			t.Fatalf("%s: %v", src, err)
		}
		if p.calls() != 0 || len(r.ev.bad)+len(r.ev.done) != 0 || r.led.Usage(wsA, translation.MonthStart(t0), "p1").Chars != 0 {
			t.Fatalf("%s: a same-language call must do nothing", src)
		}
	}
}

func TestLocalDetectionSameLanguage(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	in := docIn("", english)
	in.TargetLang = "en"
	if _, err := r.svc.TranslateDoc(ctx, skActor, in); !errors.Is(err, translation.ErrSameLanguage) || p.calls() != 0 {
		t.Fatalf("err %v calls %d", err, p.calls())
	}
}

func TestLanguageAndSettingsGuards(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	p.langs = []string{"en", "es"}
	r := newRig(t, nil, refOf(t, "p1", p))
	r.ws.set.Enabled = false
	if _, err := r.svc.TranslateDoc(ctx, skActor, docIn("en", "Hello there")); !errors.Is(err, translation.ErrDisabled) {
		t.Fatalf("disabled: %v", err)
	}
	r.ws.set.Enabled = true
	in := docIn("en", "Hello there")
	in.TargetLang = "xx"
	if _, err := r.svc.TranslateDoc(ctx, skActor, in); !errors.Is(err, translation.ErrTargetLangDisabled) {
		t.Fatalf("disabled target: %v", err)
	}
	in.TargetLang = "fr"
	if _, err := r.svc.TranslateDoc(ctx, skActor, in); !errors.Is(err, translation.ErrBadLanguage) {
		t.Fatalf("no provider has fr: %v", err)
	}
	if len(r.ev.bad) != 1 || r.ev.bad[0].ErrorCode != "bad_language" || p.calls() != 0 {
		t.Fatalf("events %+v calls %d", r.ev.bad, p.calls())
	}
}

func TestTargetInputGuards(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	id := uuid.New()
	in := translation.TargetInput{Kind: "comment", ID: id, TargetLang: "es", SourceLang: "en"}
	r.loader.c = translation.Content{Text: "Hello there", Version: 4}
	r.loader.err = translation.ErrNotFound
	if _, err := r.svc.TranslateTarget(ctx, skActor, in); !errors.Is(err, translation.ErrNotFound) || p.calls() != 0 {
		t.Fatalf("loader error must pass through: %v", err)
	}
	r.loader.err = nil
	in.ExpectedVersion = 3
	_, err := r.svc.TranslateTarget(ctx, skActor, in)
	var ce *translation.ConflictError
	if !errors.As(err, &ce) || ce.Current != 4 || !errors.Is(err, translation.ErrConflict) {
		t.Fatalf("version conflict: %v", err)
	}
	in.ExpectedVersion, in.Kind = 4, "nope"
	if _, err := r.svc.TranslateTarget(ctx, skActor, in); !errors.Is(err, translation.ErrNoLoader) {
		t.Fatalf("unknown kind: %v", err)
	}
	r.acc.deny["translation.use"] = translation.ErrForbidden
	in.Kind = "comment"
	if _, err := r.svc.TranslateTarget(ctx, skActor, in); !errors.Is(err, translation.ErrForbidden) || len(r.ev.bad) != 0 {
		t.Fatalf("denied access: %v events %+v", err, r.ev.bad)
	}
}

func TestSizeLimitAndBadInput(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	big := make([]byte, translation.MaxSourceChars+1)
	for i := range big {
		big[i] = 'a'
	}
	if _, err := r.svc.TranslateDoc(ctx, skActor, docIn("en", string(big))); !errors.Is(err, translation.ErrTooLargeInput) || p.calls() != 0 {
		t.Fatalf("too large: %v", err)
	}
	if _, err := r.svc.TranslateDoc(ctx, skActor, translation.DocInput{TargetLang: "es"}); !errors.Is(err, translation.ErrBadInput) {
		t.Fatalf("empty: %v", err)
	}
	if _, err := r.svc.TranslateDoc(ctx, skActor, translation.DocInput{Doc: []byte("not json"), TargetLang: "es", SourceLang: "en"}); !errors.Is(err, translation.ErrBadInput) {
		t.Fatalf("bad doc: %v", err)
	}
}

func TestAtomsByEntryPoint(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	mustDoc(t, r, docIn("en", "Hello there"))
	in := docIn("en", "Hello there")
	in.TargetType = translation.TargetKBArticle
	mustDoc(t, r, in)
	if _, err := r.svc.TestText(ctx, skActor, translation.TestInput{Text: "Hello there", TargetLang: "es", SourceLang: "en"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"translation.reply_preview", "translation.use", "translation.glossary.read"}
	for i, a := range r.acc.atoms {
		if a != want[i] {
			t.Fatalf("atoms %q", r.acc.atoms)
		}
	}
}
