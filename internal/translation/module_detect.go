package translation

import (
	"strings"
	"unicode"

	"github.com/abadojack/whatlanggo"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

// Local detector thresholds (RULE-27) and the amount of text it looks at (it must stay under 1 ms for 2 KB).
const (
	minDetectLetters = 20
	minDetectConf    = 0.6
	maxDetectRunes   = 4000
)

// DetectLanguage detects the language of text locally (F24 8.10, RULE-27). URLs, e-mail addresses, handles and other protected spans
// are left out; fewer than 20 letters or a confidence below 0.6 gives an empty Lang. The code is the base language (never pt-BR).
func DetectLanguage(text string) Detection {
	if r := []rune(text); len(r) > maxDetectRunes {
		text = string(r[:maxDetectRunes])
	}
	b, err := segment.ExtractText(text, segment.Options{})
	if err != nil {
		return Detection{}
	}
	return detectStripped(stripTokens(b.Source))
}

// detectStripped runs the detector over text that holds no tokens.
func detectStripped(s string) Detection {
	if letters(s) < minDetectLetters {
		return Detection{}
	}
	info := whatlanggo.Detect(s)
	code := info.Lang.Iso6391()
	if code == "" || info.Confidence < minDetectConf {
		return Detection{}
	}
	return Detection{Lang: code, Confidence: info.Confidence}
}

// stripTokens removes the p, g and r tokens of s.
func stripTokens(s string) string {
	toks, err := segment.Scan(s)
	if err != nil {
		return ""
	}
	var sb strings.Builder
	pos := 0
	for _, t := range toks {
		sb.WriteString(s[pos:t.Start])
		pos = t.End
	}
	sb.WriteString(s[pos:])
	return sb.String()
}

func letters(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

// baseLang is the base language of a BCP-47 tag in lower case ("pt-BR" gives "pt").
func baseLang(tag string) string {
	tag = strings.ToLower(tag)
	if i := strings.IndexAny(tag, "-_"); i >= 0 {
		return tag[:i]
	}
	return tag
}

// sameLanguage compares base languages (RULE-3).
func sameLanguage(a, b string) bool { return a != "" && b != "" && baseLang(a) == baseLang(b) }
