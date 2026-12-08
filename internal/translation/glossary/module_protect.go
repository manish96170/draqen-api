package glossary

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

// Plan is what Protect needs besides the block. Auto may be nil (no glossary). Excluded holds the entries a retry
// leaves out (F24 8.4).
type Plan struct {
	Auto     *Automaton
	Rules    Rules
	Target   string
	Mode     segment.Mode
	Excluded map[uuid.UUID]struct{}
}

var entityRe = regexp.MustCompile(`&(?:amp|lt|gt);`)

// Protect replaces the glossary matches of b.Source by g tokens (F24 8.4). The p and r tokens of the block are
// opaque: no match may touch one, and in XML mode none may touch an entity (RULE-12). Ids of the new tokens start
// after every id of the block, so they cannot collide with its tokens. The result depends on the inputs only.
//
// Errors: ErrCollision (the block does not match its own tokens), ErrTooManyBlock, ErrTooManyCandidates and the
// scan errors. A caller must treat each as a failed segment, never as "no terms".
func Protect(b segment.Block, pl Plan) (Protected, error) {
	blocked, err := blockedSpans(b, pl.Mode)
	if err != nil {
		return Protected{}, err
	}
	var ms []Match
	if pl.Auto != nil {
		opt := Options{Blocked: blocked, Excluded: pl.Excluded}
		if ms, err = pl.Auto.Match(b.Source, opt); err != nil {
			return Protected{}, err
		}
	}
	p := Protected{Tokens: make(map[string]Token, len(ms)), Block: b, Mode: pl.Mode}
	var sb strings.Builder
	pos, next := 0, firstFreeID(b)
	for _, m := range ms {
		sb.WriteString(b.Source[pos:m.Start])
		t := resolve(pl.Rules[m.Entry.ID], pl.Target, pl.Mode, b.Source[m.Start:m.End])
		t.N, t.EntryID = next, m.Entry.ID
		s, err := segment.Render(pl.Mode, segment.KindGlossary, next)
		if err != nil {
			return Protected{}, fmt.Errorf("glossary: render token: %w", err)
		}
		t.ID = "g" + itoa(next)
		p.Tokens[t.ID] = t
		sb.WriteString(s)
		pos, next = m.End, next+1
	}
	sb.WriteString(b.Source[pos:])
	p.Text = sb.String()
	return p, nil
}

func blockedSpans(b segment.Block, mode segment.Mode) ([]Span, error) {
	toks, err := segment.Scan(b.Source)
	if err != nil {
		return nil, err
	}
	if len(toks) != len(b.Atoms)+2*len(b.Runs) {
		return nil, ErrCollision
	}
	out := make([]Span, 0, len(toks))
	for _, t := range toks {
		out = append(out, Span{t.Start, t.End})
	}
	if mode == segment.XML {
		es := entityRe.FindAllStringIndex(b.Source, MaxBlockedSpans+1)
		if len(es) > MaxBlockedSpans {
			return nil, ErrTooManyBlock
		}
		for _, e := range es {
			out = append(out, Span{e[0], e[1]})
		}
	}
	return out, nil
}

// firstFreeID is the first id above every id the block uses, whatever its NextID says.
func firstFreeID(b segment.Block) int {
	n := b.NextID
	for k := range b.Atoms {
		n = max(n, k+1)
	}
	for k := range b.Runs {
		n = max(n, k+1)
	}
	return n
}
