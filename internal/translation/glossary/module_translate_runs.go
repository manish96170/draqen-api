package glossary

import (
	"context"
	"strings"

	"github.com/manish96170/draqen-api/internal/translation/segment"
)

// perRun is the retry of F24 8.4 step F: the p and r tokens stay where they are, outside every string, and each
// piece of text between them is translated alone, glossary-protected on its own. White space around a piece is kept
// as it was. The pieces are joined without anything added.
func (d *driver) perRun(ctx context.Context) (attempt, error) {
	src := d.in.Block.Source
	toks, err := segment.Scan(src)
	if err != nil {
		return attempt{reason: ReasonTooBig}, nil
	}
	var pieces [][2]int
	pos := 0
	for _, t := range toks {
		pieces, pos = addPiece(pieces, pos, t.Start), t.End
	}
	pieces = addPiece(pieces, pos, len(src))
	if len(pieces) > MaxRunPieces {
		return attempt{reason: ReasonRunLimit}, nil
	}
	var out strings.Builder
	res := attempt{}
	pos = 0
	for _, pc := range pieces {
		out.WriteString(src[pos:pc[0]])
		pos = pc[1]
		a, err := d.piece(ctx, src[pc[0]:pc[1]])
		if err != nil || !a.ok() {
			return a, err
		}
		out.WriteString(a.text)
		res.applied = append(res.applied, a.applied...)
	}
	out.WriteString(src[pos:])
	res.text = out.String()
	if err := segment.Validate(d.in.Block, d.in.Mode, res.text); err != nil {
		res.dmg = &Error{Problems: structural(err)}
	}
	return res, nil
}

func addPiece(ps [][2]int, from, to int) [][2]int {
	if to > from {
		return append(ps, [2]int{from, to})
	}
	return ps
}

// piece translates the text between two tokens, keeping its leading and trailing white space.
func (d *driver) piece(ctx context.Context, s string) (attempt, error) {
	core := strings.TrimSpace(s)
	if core == "" {
		return attempt{text: s}, nil
	}
	lead := s[:strings.Index(s, core)]
	trail := s[len(lead)+len(core):]
	b := segment.Block{Source: core, Translatable: hasWord(core)}
	a, err := d.whole(ctx, b, 1, true)
	if err == nil && a.ok() {
		a.text = lead + a.text + trail
	}
	return a, err
}
