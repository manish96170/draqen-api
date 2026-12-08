package segment

import "strings"

// Problem is one defect of a translated text.
type Problem struct {
	Code string
	ID   string
}

// ValidationError lists the defects of one translated text (at most maxProblemsPerText). Code and ID are those of the
// first one, so errors.As gives a code to switch on.
type ValidationError struct{ Problems []Problem }

func (e *ValidationError) Error() string {
	return "segment: " + e.Problems[0].Code + " " + e.Problems[0].ID
}

// IDs returns the ids of the problems, for the retry driver of F24 8.4.
func (e *ValidationError) IDs() []string {
	out := make([]string, 0, len(e.Problems))
	for _, p := range e.Problems {
		out = append(out, p.ID)
	}
	return out
}

type check struct {
	b      Block
	mode   Mode
	probs  []Problem
	atoms  map[int]int
	opens  map[int]int
	closes map[int]int
	cur    int
}

func (c *check) add(code, id string) {
	if len(c.probs) < maxProblemsPerText {
		c.probs = append(c.probs, Problem{code, id})
	}
}

// Validate checks a translated block string: every p token and every run pair of the block exactly once, run pairs
// opened before they close and not nested, nothing else that looks like a token (unknown ids, kindless or malformed
// forms, forms of the other markup mode, stray brackets). Atoms may move (word order differs between languages).
func Validate(b Block, m Mode, translated string) error {
	toks, err := Scan(translated)
	if err != nil {
		return &ValidationError{Problems: []Problem{{CodeScanLimit, ""}}}
	}
	c := &check{b: b, mode: m, atoms: map[int]int{}, opens: map[int]int{}, closes: map[int]int{}, cur: -1}
	rest, pos := strings.Builder{}, 0
	for _, t := range toks {
		rest.WriteString(translated[pos:t.Start])
		pos = t.End
		c.token(translated, t)
	}
	rest.WriteString(translated[pos:])
	if strings.ContainsAny(rest.String(), "\u27e6\u27e7") {
		c.add(CodeMalformed, "")
	}
	c.finish()
	if len(c.probs) == 0 {
		return nil
	}
	return &ValidationError{Problems: c.probs}
}

func (c *check) token(s string, t Token) {
	xml := s[t.Start] == '<'
	_, isAtom := c.b.Atoms[t.N]
	_, isRun := c.b.Runs[t.N]
	switch {
	case !t.Valid || xml != (c.mode == XML):
		c.add(CodeMalformed, t.ID())
	case t.Role == Atom && t.Kind == KindProtected && isAtom:
		c.atoms[t.N]++
	case t.Role == Open && isRun:
		c.opens[t.N]++
		if c.cur >= 0 {
			c.add(CodeOrder, t.ID())
		}
		c.cur = t.N
	case t.Role == Close && ((t.Kind == KindRun && isRun) || t.N < 0):
		c.close(t)
	default:
		c.add(CodeUnknown, t.ID())
	}
}

func (c *check) close(t Token) {
	n := t.N
	if n < 0 {
		n = c.cur
	}
	if c.cur < 0 || n != c.cur {
		c.add(CodeOrder, t.ID())
		return
	}
	c.closes[n]++
	c.cur = -1
}

func (c *check) finish() {
	for n := 0; n < c.b.NextID; n++ {
		if _, ok := c.b.Atoms[n]; ok {
			c.count(c.atoms[n], "p"+itoa(n), c.atoms[n])
		} else if _, ok := c.b.Runs[n]; ok {
			c.count(c.opens[n], "r"+itoa(n), c.closes[n])
		}
	}
}

func (c *check) count(opens int, id string, closes int) {
	switch {
	case opens > 1 || closes > 1:
		c.add(CodeDuplicated, id)
	case opens == 0 && closes == 0:
		c.add(CodeMissing, id)
	case opens != closes:
		c.add(CodeMissing, id)
	}
}

// ValidateBlock validates the translation of Blocks[i]; an index out of range is CodeCount.
func (ex *Extraction) ValidateBlock(i int, translated string) error {
	if ex == nil || i < 0 || i >= len(ex.Blocks) {
		return &Error{Code: CodeCount}
	}
	return Validate(ex.Blocks[i], ex.Mode, translated)
}

// RequireText fails with CodeEmpty when the block has text to translate and the translation has none (no letter or
// digit outside the tokens). Validate does not check this: an empty text passes it for a block without tokens.
func RequireText(b Block, translated string) error {
	if !b.Translatable {
		return nil
	}
	toks, err := Scan(translated)
	if err != nil {
		return &Error{Code: CodeScanLimit}
	}
	pos := 0
	for _, t := range toks {
		if hasWord(translated[pos:t.Start]) {
			return nil
		}
		pos = t.End
	}
	if hasWord(translated[pos:]) {
		return nil
	}
	return &Error{Code: CodeEmpty}
}
