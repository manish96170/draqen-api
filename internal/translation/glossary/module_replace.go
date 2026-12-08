package glossary

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

// baseLang is the base language of a tag: "pt-BR" gives "pt".
func baseLang(tag string) string {
	if i := strings.IndexAny(tag, "-_"); i >= 0 {
		return tag[:i]
	}
	return tag
}

// resolve gives what replaces the matched text and the status (RULE-11): replacements[target], else
// replacements[base(target)], else keep_fallback. original is the source text as it stands in the block string.
func resolve(r Rule, target string, mode segment.Mode, original string) Token {
	t := Token{Original: original, Insert: original, Status: StatusKeep}
	if r.Action != ActionReplace {
		return t
	}
	rep := r.Replacements[target]
	if rep == "" {
		rep = r.Replacements[baseLang(target)]
	}
	if rep == "" || !safeReplacement(rep) {
		t.Status = StatusKeepFallback
		return t
	}
	t.Status, t.Replacement, t.Insert = StatusReplace, rep, segment.EscapeText(mode, rep)
	return t
}

// safeReplacement is false for a term that is too long, not UTF-8, or could be read as a placeholder: it would let
// an entry forge a token of the segment.
func safeReplacement(s string) bool {
	if len(s) > MaxReplacementBytes || !utf8.ValidString(s) || strings.ContainsAny(s, "\u27e6\u27e7") {
		return false
	}
	toks, err := segment.Scan(s)
	return err == nil && len(toks) == 0
}

func itoa(n int) string { return strconv.Itoa(n) }
