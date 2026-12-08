package deepl_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/deepl"
)

func TestTargetCodeGolden(t *testing.T) {
	cases := map[string]string{
		"en": "EN-US", "en-US": "EN-US", "en-GB": "EN-GB", "en-AU": "EN-GB", "en-CA": "EN-US", "en-XX": "EN-US", "EN-gb": "EN-GB",
		"pt": "PT-BR", "pt-BR": "PT-BR", "pt-PT": "PT-PT", "pt-AO": "PT-PT",
		"zh": "ZH-HANS", "zh-CN": "ZH-HANS", "zh-Hans": "ZH-HANS", "zh-TW": "ZH-HANT", "zh-Hant": "ZH-HANT", "zh-HK": "ZH-HANT",
		"no": "NB", "nb": "NB", "nn": "NB", "es": "ES", "es-MX": "ES", "fr-CA": "FR", "de": "DE", "ja": "JA", "fil": "FIL",
	}
	for in, want := range cases {
		if got, err := deepl.TargetCode(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "e", "en_US", "en-", "x y", "en\n", "1234"} {
		if _, err := deepl.TargetCode(bad); providers.Classify(err) != providers.ClassBadLang {
			t.Errorf("%q accepted", bad)
		}
		if _, err := deepl.SourceCode(bad); providers.Classify(err) != providers.ClassBadLang {
			t.Errorf("source %q accepted", bad)
		}
	}
}

func TestSourceCodeGolden(t *testing.T) {
	cases := map[string]string{"en": "EN", "en-GB": "EN", "pt-BR": "PT", "zh-Hant": "ZH", "no": "NB", "de": "DE"}
	for in, want := range cases {
		if got, err := deepl.SourceCode(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
}
