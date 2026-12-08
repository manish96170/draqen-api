package translation_test

import (
	"encoding/hex"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation"
)

func baseKey() translation.KeyInput {
	return translation.KeyInput{
		SourceHash: translation.SourceHash("Hello \u27e6p1\u27e7 world"), SourceLang: "en", TargetLang: "es",
		ProviderKind: "deepl", ProviderID: "p-1", Engine: "v2", Glossaries: map[string]int{"g2": 3, "g1": 7},
		Markup: "xml", Formality: "more",
	}
}

func keyHex(t *testing.T, in translation.KeyInput) string {
	t.Helper()
	k, err := translation.CacheKey(in)
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(k[:])
}

// The golden vector pins the v1 layout: a change here invalidates every cached row and must bump KeyVersion.
func TestCacheKeyGoldenVector(t *testing.T) {
	const want = "3431b89dbb6b0e9427275f87b85f7686b03da2dc1b16ba802fdf908abb262dc4"
	if got := keyHex(t, baseKey()); got != want {
		t.Fatalf("key = %s, want %s", got, want)
	}
}

func TestCacheKeyEveryFieldChangesTheKey(t *testing.T) {
	base := keyHex(t, baseKey())
	muts := map[string]func(*translation.KeyInput){
		"source":    func(k *translation.KeyInput) { k.SourceHash = translation.SourceHash("other") },
		"srclang":   func(k *translation.KeyInput) { k.SourceLang = "fr" },
		"tgtlang":   func(k *translation.KeyInput) { k.TargetLang = "de" },
		"kind":      func(k *translation.KeyInput) { k.ProviderKind = "google" },
		"id":        func(k *translation.KeyInput) { k.ProviderID = "p-2" },
		"engine":    func(k *translation.KeyInput) { k.Engine = "v3" },
		"glossver":  func(k *translation.KeyInput) { k.Glossaries = map[string]int{"g2": 3, "g1": 8} },
		"glossid":   func(k *translation.KeyInput) { k.Glossaries = map[string]int{"g2": 3, "g9": 7} },
		"glossnone": func(k *translation.KeyInput) { k.Glossaries = nil },
		"markup":    func(k *translation.KeyInput) { k.Markup = "plain" },
		"formality": func(k *translation.KeyInput) { k.Formality = "less" },
	}
	for name, mut := range muts {
		in := baseKey()
		mut(&in)
		if keyHex(t, in) == base {
			t.Errorf("changing %s did not change the key", name)
		}
	}
}

func TestCacheKeyIsOrderIndependentAndBoundaryTight(t *testing.T) {
	a := baseKey()
	b := baseKey()
	b.Glossaries = map[string]int{"g1": 7, "g2": 3}
	if keyHex(t, a) != keyHex(t, b) {
		t.Fatal("glossary map order changed the key")
	}
	x, y := baseKey(), baseKey()
	x.SourceLang, x.TargetLang = "e", "nes"
	y.SourceLang, y.TargetLang = "en", "es"
	if keyHex(t, x) == keyHex(t, y) {
		t.Fatal("field boundaries are not length-prefixed")
	}
}

func TestCacheKeyRejectsIncompleteInput(t *testing.T) {
	for _, in := range []translation.KeyInput{{}, {SourceLang: "en", TargetLang: "es"}, {SourceLang: "en", ProviderKind: "x"}} {
		if _, err := translation.CacheKey(in); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
}
