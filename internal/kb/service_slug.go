package kb

import (
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// ReservedCategorySlugs are the words a depth-1 category slug may not use (RULE-14); they are routes of the public site.
var ReservedCategorySlugs = []string{"search", "sitemap.xml", "robots.txt", "_assets", "_media", "public", "api", "c", "a"}

// DefaultSlug is the slug of a title that has no Latin letter or digit.
const DefaultSlug = "untitled"

var fold = map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'ø': "o", 'đ': "d", 'ð': "d", 'þ': "th", 'ł': "l", 'ħ': "h", 'ı': "i"}

// Slugify makes the `[a-z0-9-]` slug of a title (RULE-1): accents are removed (NFKD), a few Latin letters are folded (ß, æ, ø ...),
// every other run of characters becomes one hyphen, the result is trimmed at MaxSlugLen on a hyphen boundary when it can be.
// Letters of non-Latin scripts are dropped: there is no transliteration yet (RULE-1 asks for it; the dependency is an OWNER decision),
// so a title without any Latin letter or digit gives DefaultSlug until the owner decides. Slugify is pure and idempotent.
func Slugify(title string) string {
	var b strings.Builder
	dash := true
	for _, r := range norm.NFKD.String(strings.ToLower(title)) {
		if f, ok := fold[r]; ok {
			b.WriteString(f)
			dash = false
			continue
		}
		switch {
		case r < 128 && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9'):
			b.WriteRune(r)
			dash = false
		case unicode.Is(unicode.Mn, r):
		case !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	s := trimDashes(b.String())
	if len(s) > MaxSlugLen {
		s = cutAtDash(s, MaxSlugLen)
	}
	if s == "" {
		return DefaultSlug
	}
	return s
}

func trimDashes(s string) string { return strings.Trim(s, "-") }

func cutAtDash(s string, n int) string {
	if len(s) <= n {
		return trimDashes(s)
	}
	cut := s[:n]
	if s[n] != '-' {
		if i := strings.LastIndexByte(cut, '-'); i >= n/2 {
			cut = cut[:i]
		}
	}
	return trimDashes(cut)
}

// ValidSlug reports whether s is a stored slug: `[a-z0-9-]`, 1..MaxSlugLen, no leading, trailing or double hyphen.
func ValidSlug(s string) bool {
	if s == "" || len(s) > MaxSlugLen || s[0] == '-' || s[len(s)-1] == '-' || strings.Contains(s, "--") {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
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
func WithSuffix(base string, n int) (string, bool) {
	if !ValidSlug(base) {
		return "", false
	}
	if n < 2 {
		return base, true
	}
	suf := "-" + strconv.Itoa(n)
	out := cutAtDash(base, MaxSlugLen-len(suf)) + suf
	return out, ValidSlug(out)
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
func WithPathSuffix(path string, n int) (string, bool) {
	if !ValidPath(path) {
		return "", false
	}
	i := strings.LastIndexByte(path, '/')
	last, ok := WithSuffix(path[i+1:], n)
	return path[:i+1] + last, ok
}

// NextFreePath is NextFreeSlug for a category path (owner decision B78-KBPATH1, D17-2): on a collision the writer appends -2, -3 ...
// to the last segment in the same transaction, without refusing and without manual cleanup. taken is asked for full paths. The new
// last segment is the slug to store with the category. ok is false for an invalid path.
func NextFreePath(path string, taken func(string) bool, limit int) (free string, ok bool) {
	if !ValidPath(path) {
		return "", false
	}
	return nextFree(path, taken, limit, WithPathSuffix)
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
