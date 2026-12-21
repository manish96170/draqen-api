package kb

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// ReservedCategorySlugs are the words a depth-1 category slug may not use (RULE-14); they are routes of the public site.
var ReservedCategorySlugs = []string{"search", "sitemap.xml", "robots.txt", "_assets", "_media", "public", "api", "c", "a"}

// DefaultSlug is the slug of a title that has no Latin letter or digit.
const DefaultSlug = "untitled"

// keep reports whether r may appear in a slug: a Unicode letter or digit, or a combining mark (a mark belongs to the letter before it: the
// vowel signs and the virama of Indic scripts and the diacritics of NFC-resistant sequences).
func keep(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }

// NormalizeSlug is the NFC form of s: every uniqueness and redirect comparison of a slug or a path uses it (B85-SLUGSCRIPT1).
func NormalizeSlug(s string) string { return norm.NFC.String(s) }

// Slugify makes the slug of a title (RULE-1, owner decision B85-SLUGSCRIPT1, Dec 19 2026): the title is lower-cased and NFC-normalised,
// Unicode letters and digits are KEPT in their own script (Arabic, Chinese, Japanese, Cyrillic ... and accents) with NO transliteration, every
// run of spaces or hyphens becomes one hyphen, EVERY OTHER character is dropped without a hyphen ("a!b" is "ab", a zero-width character inside a
// word leaves no break), hyphens at the ends are trimmed and the result is cut at MaxSlugLen CHARACTERS on a hyphen boundary when it can be. A
// title without any letter or digit gives DefaultSlug. Slugify is pure and idempotent. The length unit (characters) is the contract's maxLength; the unit for native scripts is an owner item.
func Slugify(title string) string { return SlugifyCap(title, MaxSlugLen) }

// SlugifyCap is Slugify with its own cap in code points (the category cap is 60); see TruncateSlug for how the cut is made.
func SlugifyCap(title string, max int) string {
	var b strings.Builder
	dash := true
	for _, r := range NormalizeSlug(strings.ToLower(title)) {
		switch {
		case keep(r) && (!dash || !unicode.IsMark(r)):
			b.WriteRune(r)
			dash = false
		case (unicode.IsSpace(r) || r == '-') && !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	s := NormalizeSlug(trimDashes(b.String()))
	s = TruncateSlug(s, max)
	if s == "" {
		return TruncateSlug(DefaultSlug, max)
	}
	return s
}

func trimDashes(s string) string { return strings.Trim(s, "-") }

// TruncateSlug cuts the NFC slug s to at most max code points without a new dependency and without splitting a grapheme: it cuts at the last
// hyphen before the limit (a hyphen is never inside a grapheme); a single word longer than the limit is cut at the last cluster boundary
// within the limit. A boundary is never before a combining mark or joiner and never right after a virama, even with combining marks between it and the cut (any code point with combining class 9,
// so a Devanagari conjunct such as "क्षि" stays whole); when even the first cluster is longer than max (a tiny cap), the cut is the longest prefix that does not end in a virama or joiner.
// The URL-encoded length is not capped. The result has no trailing hyphen.
func TruncateSlug(s string, max int) string {
	r := []rune(s)
	if max < 1 || len(r) <= max {
		return trimDashes(s)
	}
	if r[max] == '-' {
		return trimDashes(string(r[:max]))
	}
	if i := lastDash(r[:max]); i > 0 {
		return trimDashes(string(r[:i]))
	}
	for end := max; end > 0; end-- {
		if clusterBoundary(r, end) {
			return trimDashes(string(r[:end]))
		}
	}
	end := max
	for end > 1 && (isExtender(r[end-1]) && !unicode.IsMark(r[end-1]) || isVirama(r[end-1]) || isJoiner(r[end-1])) {
		end--
	}
	return trimDashes(string(r[:end]))
}

// clusterBoundary reports whether a cut before r[i] (0 < i < len(r)) leaves whole clusters on both sides.
func clusterBoundary(r []rune, i int) bool {
	if i >= len(r) {
		return true
	}
	if isExtender(r[i]) || hangulJoins(r[i-1], r[i]) {
		return false
	}
	j := i - 1
	for j > 0 && unicode.IsMark(r[j]) && !isVirama(r[j]) {
		j--
	}
	return !isVirama(r[j]) && !isJoiner(r[j])
}

// hangulJoins reports whether a and b are one Hangul syllable block (UAX #29 GB6-GB8): L x (L|V|LV|LVT), (LV|V) x (V|T), (LVT|T) x T.
func hangulJoins(a, b rune) bool {
	ca, cb := hangulClass(a), hangulClass(b)
	switch {
	case ca == hangulL:
		return cb == hangulL || cb == hangulV || cb == hangulLV || cb == hangulLVT
	case ca == hangulLV || ca == hangulV:
		return cb == hangulV || cb == hangulT
	case ca == hangulLVT || ca == hangulT:
		return cb == hangulT
	}
	return false
}

const (
	hangulNone = iota
	hangulL
	hangulV
	hangulT
	hangulLV
	hangulLVT
)

func hangulClass(r rune) int {
	switch {
	case r >= 0x1100 && r <= 0x115F, r >= 0xA960 && r <= 0xA97C:
		return hangulL
	case r >= 0x1160 && r <= 0x11A7, r >= 0xD7B0 && r <= 0xD7C6:
		return hangulV
	case r >= 0x11A8 && r <= 0x11FF, r >= 0xD7CB && r <= 0xD7FB:
		return hangulT
	case r >= 0xAC00 && r <= 0xD7A3:
		if (r-0xAC00)%28 == 0 {
			return hangulLV
		}
		return hangulLVT
	}
	return hangulNone
}

func isVirama(r rune) bool { return norm.NFC.PropertiesString(string(r)).CCC() == 9 }

// isExtender reports a code point that cannot start a cluster: a combining mark or a zero-width joiner or non-joiner.
func isExtender(r rune) bool {
	return unicode.IsMark(r) || isJoiner(r)
}

func isJoiner(r rune) bool { return r == '\u200d' || r == '\u200c' }

func lastDash(r []rune) int {
	for i := len(r) - 1; i >= 0; i-- {
		if r[i] == '-' {
			return i
		}
	}
	return -1
}

// ValidSlug reports whether s is a stored slug: NFC, lower case, Unicode letters, digits, marks and hyphens, 1..MaxSlugLen characters, no
// leading, trailing or double hyphen, and no combining mark at the start or after a hyphen (a mark belongs to the letter before it).
func ValidSlug(s string) bool {
	if s == "" || utf8.RuneCountInString(s) > MaxSlugLen || s[0] == '-' || s[len(s)-1] == '-' || strings.Contains(s, "--") || !utf8.ValidString(s) {
		return false
	}
	if !norm.NFC.IsNormalString(s) || s != strings.ToLower(s) {
		return false
	}
	prev := '-'
	for _, r := range s {
		if r != '-' && !keep(r) || unicode.IsMark(r) && prev == '-' {
			return false
		}
		prev = r
	}
	return true
}

// IsReservedCategorySlug reports whether slug is reserved at depth 1 (RULE-14); deeper levels may use these words.
func IsReservedCategorySlug(slug string, depth int) bool {
	if depth != 1 {
		return false
	}
	l := strings.ToLower(slug)
	for _, w := range ReservedCategorySlugs {
		if l == w {
			return true
		}
	}
	return false
}

// WithSuffix is base with the numeric suffix n appended (`-2`, `-3` ...); n < 2 returns base. base is shortened so that the result
// stays within MaxSlugLen. ok is false when base is not a valid slug.
func WithSuffix(base string, n int) (string, bool) { return WithSuffixCap(base, n, MaxSlugLen) }

// WithSuffixCap is WithSuffix for a slug type with its own cap (characters): the BASE is cut on a rune boundary so that base and suffix never
// exceed max (the category cap is 60, the article cap MaxSlugLen). When the suffix leaves no room for a non-empty stem the result is the empty string with ok false: the caller refuses, it never gets a slug over the cap.
func WithSuffixCap(base string, n, max int) (string, bool) {
	if !ValidSlug(base) {
		return "", false
	}
	if n < 2 {
		return base, true
	}
	suf := "-" + strconv.Itoa(n)
	stem := TruncateSlug(base, max-len(suf))
	if max-len(suf) < 1 || stem == "" {
		return "", false
	}
	out := stem + suf
	return out, utf8.RuneCountInString(out) <= max && ValidSlug(out)
}

// ValidPath reports whether p is a category path: 1..MaxCategoryDepth valid slug segments joined by `/`.
func ValidPath(p string) bool {
	segs := strings.Split(p, "/")
	if len(segs) > MaxCategoryDepth {
		return false
	}
	for _, s := range segs {
		if !ValidSlug(s) {
			return false
		}
	}
	return true
}

// NextFreeSlug returns base when taken(base) is false, else the first of base-2, base-3 ... that is free (RULE-1). The caller runs it
// in the transaction of the write with a lookup that sees that transaction's rows; the unique index stays the safety net. ok is false
// for an invalid base or after limit probes (limit <= 0 means 1000).
func NextFreeSlug(base string, taken func(string) bool, limit int) (slug string, ok bool) {
	if !ValidSlug(base) {
		return "", false
	}
	return nextFree(base, taken, limit, WithSuffix)
}

// WithPathSuffix appends the numeric suffix n to the last segment of a category path (`a/b` -> `a/b-2`); n < 2 returns path.
// ok is false when path is not a valid category path.
func WithPathSuffix(path string, n int) (string, bool) { return WithPathSuffixCap(path, n, MaxSlugLen) }

// WithPathSuffixCap is WithPathSuffix with the cap of the last segment (characters).
func WithPathSuffixCap(path string, n, max int) (string, bool) {
	if !ValidPath(path) {
		return "", false
	}
	i := strings.LastIndexByte(path, '/')
	last, ok := WithSuffixCap(path[i+1:], n, max)
	return path[:i+1] + last, ok
}

// NextFreePath is NextFreeSlug for a category path (owner decision B78-KBPATH1, D17-2): on a collision the writer appends -2, -3 ...
// to the last segment in the same transaction, without refusing and without manual cleanup. taken is asked for full paths. The new
// last segment is the slug to store with the category. ok is false for an invalid path.
func NextFreePath(path string, taken func(string) bool, limit int) (free string, ok bool) {
	return NextFreePathCap(path, taken, limit, MaxSlugLen)
}

// NextFreePathCap is NextFreePath with the cap of the last segment (characters).
func NextFreePathCap(path string, taken func(string) bool, limit, max int) (free string, ok bool) {
	if !ValidPath(path) {
		return "", false
	}
	return nextFree(path, taken, limit, func(p string, n int) (string, bool) { return WithPathSuffixCap(p, n, max) })
}

func nextFree(base string, taken func(string) bool, limit int, with func(string, int) (string, bool)) (string, bool) {
	if limit <= 0 {
		limit = 1000
	}
	if !taken(base) {
		return base, true
	}
	for n := 2; n < limit+2; n++ {
		c, ok := with(base, n)
		if !ok {
			return "", false
		}
		if !taken(c) {
			return c, true
		}
	}
	return "", false
}
