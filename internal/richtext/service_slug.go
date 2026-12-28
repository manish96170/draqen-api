package richtext

import (
	"strconv"
	"strings"
	"unicode"

	nfc "golang.org/x/text/unicode/norm"
)

const maxSlug = 64

type slugger struct{ used map[string]int }

func newSlugger() *slugger { return &slugger{used: map[string]int{}} }

// slugBase lowercases (NFKC) and keeps letters, digits and combining marks; every other run becomes one hyphen.
func slugBase(text string) string {
	var b strings.Builder
	dash, n := false, 0
	for _, r := range strings.ToLower(nfc.NFKC.String(cleanText(text))) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) {
			dash = b.Len() > 0
			continue
		}
		if dash {
			b.WriteByte('-')
			dash = false
		}
		if n++; n > maxSlug {
			break
		}
		b.WriteRune(r)
	}
	if s := strings.TrimRight(b.String(), "-"); s != "" {
		return s
	}
	return "section"
}

// next returns the id of the next heading of the document: the base slug, then base-2, base-3 for duplicates.
func (s *slugger) next(text string) string {
	base := slugBase(text)
	for {
		s.used[base]++
		if s.used[base] == 1 {
			return base
		}
		cand := base + "-" + strconv.Itoa(s.used[base])
		if s.used[cand] == 0 {
			s.used[cand] = 1
			return cand
		}
	}
}

type headRef struct {
	Anchor
	top    int
	nested bool
}

func collectHeadings(root map[string]any) []headRef {
	var out []headRef
	sl := newSlugger()
	var walk func(n map[string]any, top int, nested bool)
	walk = func(n map[string]any, top int, nested bool) {
		if n["type"] == "heading" {
			t := textOf(n)
			out = append(out, headRef{Anchor{len(out), attrInt(n, "level"), sl.next(t), t}, top, nested})
			return
		}
		for _, k := range kidsOf(n) {
			walk(k, top, true)
		}
	}
	for i, b := range kidsOf(root) {
		walk(b, i, false)
	}
	return out
}

// HeadingAnchors lists the headings of d in document order with the ids ToHTML writes. KB-15 must call this function and
// not reimplement the slug rules. Ids are derived, not stored: renaming or reordering headings changes them.
func HeadingAnchors(d Doc) ([]Anchor, error) {
	root, err := loadDoc(d)
	if root == nil || err != nil {
		return nil, err
	}
	refs := collectHeadings(root)
	out := make([]Anchor, len(refs))
	for i, r := range refs {
		out[i] = r.Anchor
	}
	return out, nil
}
