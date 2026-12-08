package glossary

import "unicode"

// scriptless lists the scripts written without word separators (RULE-10).
var scriptless = []*unicode.RangeTable{
	unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar,
}

func isScriptless(r rune) bool { return unicode.IsOneOf(scriptless, r) }

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_'
}

// boundaryOK is the boundary rule of F24 8.4 on the original runes [s,e).
// Apostrophe and hyphen are not word runes, so they count as boundaries.
func boundaryOK(mode Mode, text []rune, s, e int) bool {
	if mode != ModeExact && mode != ModeWord {
		return true
	}
	if isScriptless(text[s]) || isScriptless(text[e-1]) {
		return true
	}
	return (s == 0 || !isWordRune(text[s-1])) && (e == len(text) || !isWordRune(text[e]))
}

func equalsExact(text []rune, term string) bool {
	return string(text) == term
}
