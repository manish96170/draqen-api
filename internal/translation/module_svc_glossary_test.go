package translation_test

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/translation"
	"github.com/manish96170/draqen-api/internal/translation/glossary"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

var (
	entryKeep    = uuid.MustParse("0000e001-0000-4000-8000-000000000001")
	entryReplace = uuid.MustParse("0000e002-0000-4000-8000-000000000002")
	glossaryID   = uuid.MustParse("0000a001-0000-4000-8000-000000000003")
)

type skGlossaries struct {
	g     translation.ActiveGlossary
	calls int
}

func (s *skGlossaries) Active(context.Context, uuid.UUID, *uuid.UUID, *uuid.UUID, string) (translation.ActiveGlossary, error) {
	s.calls++
	return s.g, nil
}

func activeGlossary(t *testing.T, version int) translation.ActiveGlossary {
	t.Helper()
	a, err := glossary.Build([]glossary.Entry{
		{ID: entryKeep, Scope: glossary.ScopeWorkspace, Mode: glossary.ModeWord, Term: "Draqen"},
		{ID: entryReplace, Scope: glossary.ScopeTeam, Mode: glossary.ModeWord, Term: "ticket"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return translation.ActiveGlossary{Auto: a, Versions: map[string]int{glossaryID.String(): version},
		Rules: glossary.Rules{entryKeep: {Action: glossary.ActionKeep},
			entryReplace: {Action: glossary.ActionReplace, Replacements: map[string]string{"es": "caso"}}},
		Meta: map[uuid.UUID]translation.EntryMeta{entryKeep: {GlossaryID: glossaryID, Scope: "workspace"}}}
}

func glossRig(t *testing.T, p *spy, g *skGlossaries) *rig {
	t.Helper()
	r := newRig(t, nil, refOf(t, "p1", p))
	r.setGlossaries(t, g)
	return r
}

func TestGlossaryTermsAreProtectedReplacedAndReported(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	g := &skGlossaries{g: activeGlossary(t, 1)}
	r := glossRig(t, p, g)
	res := mustDoc(t, r, docIn("en", "Open a ticket in Draqen now"))
	if got := textsOf(t, res.Doc)[0]; got != "[es] Open a caso in Draqen now" {
		t.Fatalf("text %q", got)
	}
	if strings.Contains(strings.Join(p.texts(), "|"), "Draqen") || !res.GlossaryApplied || len(res.AppliedTerms) != 2 {
		t.Fatalf("provider saw %q result %+v", p.texts(), res)
	}
	var keep translation.AppliedTerm
	for _, a := range res.AppliedTerms {
		if a.EntryID == entryKeep {
			keep = a
		}
	}
	if keep.Count != 1 || keep.Action != "keep" || keep.Scope != "workspace" || keep.GlossaryID != glossaryID || r.ev.done[0].GlossaryTermsApplied != 2 {
		t.Fatalf("applied %+v event %+v", keep, r.ev.done[0])
	}
}

func TestGlossaryVersionIsPartOfTheCacheKey(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	g := &skGlossaries{g: activeGlossary(t, 1)}
	r := glossRig(t, p, g)
	mustDoc(t, r, docIn("en", "Open a ticket in Draqen now"))
	res := mustDoc(t, r, docIn("en", "Open a ticket in Draqen now"))
	if !res.CacheHit || len(res.AppliedTerms) != 2 || p.calls() != 1 {
		t.Fatalf("hit must keep the applied terms: %+v calls %d", res, p.calls())
	}
	g.g = activeGlossary(t, 2)
	if res = mustDoc(t, r, docIn("en", "Open a ticket in Draqen now")); res.CacheHit || p.calls() != 2 {
		t.Fatalf("a new glossary version must miss: %+v", res)
	}
}

func TestDroppedGlossaryTermClearsGlossaryApplied(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	gtok := regexp.MustCompile(`⟦g\d+⟧`)
	p.fn = func(s string) (string, error) { return gtok.ReplaceAllString(s, ""), nil }
	r := glossRig(t, p, &skGlossaries{g: activeGlossary(t, 1)})
	res := mustDoc(t, r, docIn("en", "Welcome to Draqen friends"))
	if res.GlossaryApplied || res.Segments.Failed != 0 || len(res.AppliedTerms) == 0 {
		t.Fatalf("%+v", res)
	}
	again := mustDoc(t, r, docIn("en", "Welcome to Draqen friends"))
	if again.GlossaryApplied || !again.CacheHit {
		t.Fatalf("a cached dropped term still reports glossary_applied=false: %+v", again)
	}
}

func TestTesterSkipProviderIsFreeAndEventless(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := glossRig(t, p, &skGlossaries{g: activeGlossary(t, 1)})
	tr, err := r.svc.TestText(ctx, skActor, translation.TestInput{Text: "Open a ticket in Draqen", TargetLang: "es", SourceLang: "en", SkipProvider: true})
	if err != nil || !tr.Skipped || tr.Text != "Open a caso in Draqen" {
		t.Fatalf("%+v %v", tr, err)
	}
	if p.calls() != 0 || len(r.ev.done) != 0 || r.led.Usage(wsA, month, "p1").Chars != 0 || r.meter.plan.Load() != 0 {
		t.Fatal("skip_provider must cost nothing and emit nothing")
	}
	long := strings.Repeat("a", translation.MaxTestChars+1)
	if _, err := r.svc.TestText(ctx, skActor, translation.TestInput{Text: long, TargetLang: "es"}); err == nil {
		t.Fatal("tester limit")
	}
	real, err := r.svc.TestText(ctx, skActor, translation.TestInput{Text: "Open a ticket", TargetLang: "es", SourceLang: "en"})
	if err != nil || real.Skipped || p.calls() != 1 || len(r.ev.done) != 1 {
		t.Fatalf("%+v %v", real, err)
	}
}

func TestMarkupModesMixAcrossFallbackAndCache(t *testing.T) {
	doc := []byte(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Read "},` +
		`{"type":"text","text":"this bold part","marks":[{"type":"bold"}]},{"type":"text","text":" at https://example.com/a?x=1&y=2 now"}]}]}`)
	in := translation.DocInput{Doc: doc, SourceLang: "en", TargetLang: "es"}
	plain := newRig(t, nil, refOf(t, "pl", newSpy(providers.KindAWSTranslate)))
	want, err := plain.svc.TranslateDoc(ctx, skActor, in)
	if err != nil {
		t.Fatal(err)
	}
	down := newSpy(providers.KindDeepL)
	down.xml = true
	down.fn = func(string) (string, error) { return "", providers.ErrTransient }
	r := newRig(t, nil, refOf(t, "x", down), refOf(t, "pl", newSpy(providers.KindAWSTranslate)))
	got, err := r.svc.TranslateDoc(ctx, skActor, in)
	if err != nil || got.Provider != "pl" || !sameJSON(t, got.Doc, want.Doc) {
		t.Fatalf("fallback into another markup mode: %v\n%s\n%s", err, got.Doc, want.Doc)
	}
	hit, err := r.svc.TranslateDoc(ctx, skActor, in)
	if err != nil || !hit.CacheHit || !sameJSON(t, hit.Doc, want.Doc) {
		t.Fatalf("cached entry of the fallback provider: %v %+v", err, hit)
	}
}

func sameJSON(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		t.Fatal("bad json")
	}
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return string(xa) == string(ya)
}
