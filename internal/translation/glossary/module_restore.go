package glossary

import (
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

// Restored is a validated translation with the glossary tokens resolved. The p and r tokens are still in Text;
// segment.Rebuild resolves them. In XML mode Text is still escaped (Rebuild unescapes it).
type Restored struct {
	Text    string
	Applied []AppliedTerm
}

// restorer collects what one pass over the translated text finds.
type restorer struct {
	p     Protected
	seen  map[string]int
	probs []Problem
	out   strings.Builder // the text with the terms in
	chk   strings.Builder // the text with a neutral rune for each g token, for the segment validator
	app   []AppliedTerm
}

func (r *restorer) add(code, id string) {
	if len(r.probs) < maxProblems {
		r.probs = append(r.probs, Problem{code, id})
	}
}

// Restore puts the target terms back (F24 8.4, RULE-13). Every glossary token of p must be there exactly once, in
// the markup of its mode, with nothing unknown or malformed; every p and r token must pass segment.Validate. A token
// may move. Any damage returns an *Error with all problems found, and no text. The output is validated again
// because a term that follows a half token could join it into one.
func Restore(translated string, p Protected) (Restored, error) {
	toks, err := segment.Scan(translated)
	if err != nil {
		return Restored{}, &Error{Problems: []Problem{{CodeScanLimit, ""}}}
	}
	r := &restorer{p: p, seen: map[string]int{}}
	pos := 0
	for _, t := range toks {
		if t.Kind != segment.KindGlossary {
			continue
		}
		r.plain(translated[pos:t.Start])
		pos = t.End
		r.token(translated, t)
	}
	r.plain(translated[pos:])
	r.missing()
	r.structure()
	if len(r.probs) > 0 {
		return Restored{}, &Error{Problems: r.probs}
	}
	if err := segment.Validate(p.Block, p.Mode, r.out.String()); err != nil {
		return Restored{}, &Error{Problems: structural(err)}
	}
	return Restored{Text: r.out.String(), Applied: r.app}, nil
}

func (r *restorer) plain(s string) {
	r.out.WriteString(s)
	r.chk.WriteString(s)
}

func (r *restorer) token(s string, t segment.Token) {
	id := t.ID()
	r.chk.WriteRune('\uFFFD')
	t0, known := r.p.Tokens[id]
	switch {
	case !t.Valid || t.Role != segment.Atom || (s[t.Start] == '<') != (r.p.Mode == segment.XML):
		r.add(CodeGlossaryMalformed, id)
	case !known:
		r.add(CodeGlossaryUnknown, id)
	default:
		r.seen[id]++
		if r.seen[id] == 2 {
			r.add(CodeGlossaryDuplicated, id)
		}
		r.out.WriteString(t0.Insert)
		r.app = append(r.app, AppliedTerm{EntryID: t0.EntryID, Status: t0.Status,
			Source: segment.UnescapeText(r.p.Mode, t0.Original), Target: t0.Replacement})
	}
}

func (r *restorer) missing() {
	var ids []string
	for id := range r.p.Tokens {
		if r.seen[id] == 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return r.p.Tokens[ids[i]].N < r.p.Tokens[ids[j]].N })
	for _, id := range ids {
		r.add(CodeGlossaryMissing, id)
	}
}

func (r *restorer) structure() {
	if err := segment.Validate(r.p.Block, r.p.Mode, r.chk.String()); err != nil {
		for _, p := range structural(err) {
			r.add(p.Code, p.ID)
		}
	}
}

func structural(err error) []Problem {
	ve, ok := err.(*segment.ValidationError)
	if !ok {
		return []Problem{{segment.CodeMalformed, ""}}
	}
	out := make([]Problem, 0, len(ve.Problems))
	for _, p := range ve.Problems {
		out = append(out, Problem{p.Code, p.ID})
	}
	return out
}
