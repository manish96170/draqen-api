package glossary

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

// attempt is the result of one try: the restored text, or the damage / reason it failed with.
type attempt struct {
	text    string
	applied []AppliedTerm
	prot    Protected
	dmg     *Error
	reason  string
	skipped bool
}

func (a attempt) ok() bool { return a.dmg == nil && a.reason == "" }

type driver struct {
	tr       Translator
	in       Input
	excluded map[uuid.UUID]struct{}
	dropped  []AppliedTerm
	calls    int
}

// TranslateSegment translates one segment through tr and validates the result (F24 8.4, RULE-13 to RULE-15).
//
// The first try sends the whole block. If it comes back damaged, the glossary terms whose token was damaged are
// dropped (their text stays literal, status dropped_retry); if a p or r token was damaged too, the retry sends the
// text between tokens one piece at a time. A second failure returns the source text with Failed set. The provider is
// called at most 1+MaxRunPieces times. Only a provider error, a cancelled context or a nil translator is an error;
// a damaged translation is an Outcome. The result depends on the inputs and the answers of tr only.
func TranslateSegment(ctx context.Context, tr Translator, in Input) (Outcome, error) {
	if tr == nil {
		return Outcome{}, ErrNoTranslator
	}
	d := &driver{tr: tr, in: in, excluded: map[uuid.UUID]struct{}{}}
	a, err := d.whole(ctx, in.Block, 0, false)
	if err != nil || a.ok() {
		return d.finish(a, err)
	}
	if a.reason != "" {
		return d.fail(a.reason), nil
	}
	d.drop(a)
	if a.dmg.Structural() {
		a, err = d.perRun(ctx)
	} else {
		a, err = d.whole(ctx, in.Block, 1, false)
	}
	return d.finish(a, err)
}

func (d *driver) finish(a attempt, err error) (Outcome, error) {
	switch {
	case err != nil:
		return Outcome{}, err
	case a.dmg != nil:
		return d.fail(ReasonDamaged), nil
	case a.reason != "":
		return d.fail(a.reason), nil
	}
	app := append(append([]AppliedTerm(nil), a.applied...), d.dropped...)
	return Outcome{Text: a.text, Applied: app, GlossaryApplied: len(d.excluded) == 0, Skipped: a.skipped,
		Calls: d.calls}, nil
}

func (d *driver) fail(reason string) Outcome {
	return Outcome{Text: d.in.Block.Source, Failed: true, Reason: reason, Calls: d.calls}
}

// drop leaves out the entries of the damaged glossary tokens of the first try.
func (d *driver) drop(a attempt) {
	for _, id := range a.dmg.GlossaryIDs() {
		t, ok := a.prot.Tokens[id]
		if !ok {
			continue
		}
		if _, dup := d.excluded[t.EntryID]; !dup {
			d.excluded[t.EntryID] = struct{}{}
			d.dropped = append(d.dropped, AppliedTerm{EntryID: t.EntryID, Status: StatusDroppedRetry,
				Source: segment.UnescapeText(d.in.Mode, t.Original)})
		}
	}
}

// whole protects, translates and restores one block.
func (d *driver) whole(ctx context.Context, b segment.Block, n int, perRun bool) (attempt, error) {
	pl := Plan{Auto: d.in.Auto, Rules: d.in.Rules, Target: d.in.Target, Mode: d.in.Mode, Excluded: d.excluded}
	p, err := Protect(b, pl)
	if err != nil {
		return attempt{reason: protectReason(err)}, nil
	}
	a := attempt{prot: p}
	raw := p.Text
	if hasWordOutside(p.Text) {
		if err := ctx.Err(); err != nil {
			return a, err
		}
		d.calls++
		req := Request{Source: d.in.Source, Target: d.in.Target, Mode: d.in.Mode, Attempt: n, PerRun: perRun}
		if raw, err = d.tr.Translate(ctx, p.Text, req); err != nil {
			return a, fmt.Errorf("%w: %w", ErrProvider, err)
		}
	} else {
		a.skipped = true
	}
	return d.restore(a, b, raw), nil
}

func (d *driver) restore(a attempt, b segment.Block, raw string) attempt {
	r, err := Restore(raw, a.prot)
	var e *Error
	if errors.As(err, &e) {
		a.dmg = e
		return a
	}
	if !a.skipped {
		if rerr := segment.RequireText(b, r.Text); rerr != nil {
			a.dmg = &Error{Problems: []Problem{{segment.CodeEmpty, ""}}}
			return a
		}
	}
	a.text, a.applied = r.Text, r.Applied
	return a
}

func protectReason(err error) string {
	switch {
	case errors.Is(err, ErrTooManyCandidates):
		return ReasonTooMany
	case errors.Is(err, ErrCollision):
		return ReasonCollision
	}
	return ReasonTooBig
}

// hasWordOutside reports whether s has a letter or digit outside its tokens.
func hasWordOutside(s string) bool {
	toks, err := segment.Scan(s)
	if err != nil {
		return true
	}
	pos := 0
	for _, t := range toks {
		if hasWord(s[pos:t.Start]) {
			return true
		}
		pos = t.End
	}
	return hasWord(s[pos:])
}

func hasWord(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
}
