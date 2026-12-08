package segment

import (
	"errors"
	"math/rand"
	"strings"
	"testing"
)

// firstToken returns the first token of a block with the given role and kind.
func firstToken(t *testing.T, src string, role Role, kind Kind) (Token, bool) {
	toks, _ := Scan(src)
	for _, k := range toks {
		if k.Role == role && k.Kind == kind {
			return k, true
		}
	}
	return Token{}, false
}

func wantCode(t *testing.T, b Block, m Mode, s, code string) {
	t.Helper()
	err := Validate(b, m, s)
	if !errHas(err, code) {
		t.Fatalf("Validate(%q) = %v, want code %q", s, err, code)
	}
}

// errHas: code "" means no error; else some problem of the error has that code.
func errHas(err error, code string) bool {
	var ve *ValidationError
	if err == nil || !errors.As(err, &ve) {
		return err == nil && code == ""
	}
	for _, p := range ve.Problems {
		if p.Code == code {
			return true
		}
	}
	return false
}

func codeOf(err error) string {
	if err == nil {
		return ""
	}
	return code(err)
}

func TestPropertyMutatedTranslationIsCaught(t *testing.T) {
	var hits [4]int
	for seed := int64(0); seed < propCases; seed++ {
		g := newGen(seed)
		for _, m := range bothModes {
			g.opt.Mode = m
			ex := mustExtract(t, string(g.doc()), g.opt)
			for _, b := range ex.Blocks {
				hits[0] += mutateAtom(t, b, m)
				hits[1] += mutateRun(t, b, m)
				hits[2] += mutateOrder(t, b, m, seed)
			}
		}
	}
	for i, n := range hits[:3] {
		if n < 50 {
			t.Errorf("mutation %d exercised %d times only: the generator is too weak", i, n)
		}
	}
}

func mutateAtom(t *testing.T, b Block, m Mode) int {
	tk, ok := firstToken(t, b.Source, Atom, KindProtected)
	if !ok {
		return 0
	}
	tok := b.Source[tk.Start:tk.End]
	wantCode(t, b, m, b.Source[:tk.Start]+b.Source[tk.End:], CodeMissing)
	wantCode(t, b, m, b.Source+tok, CodeDuplicated)
	h, _ := Render(m, KindProtected, b.NextID+5)
	wantCode(t, b, m, b.Source+h, CodeUnknown)
	wantCode(t, b, m, b.Source+"\u27e6", CodeMalformed)
	return 1
}

func mutateRun(t *testing.T, b Block, m Mode) int {
	o, ok := firstToken(t, b.Source, Open, KindRun)
	if !ok {
		return 0
	}
	toks, _ := Scan(b.Source)
	var c Token
	for _, k := range toks {
		if k.Role == Close && k.Start > o.End {
			c = k
			break
		}
	}
	src := b.Source
	wantCode(t, b, m, src[:o.Start]+src[o.End:], CodeMissing)
	wantCode(t, b, m, src[:c.Start]+src[c.End:], CodeMissing)
	open, closeTok := src[o.Start:o.End], src[c.Start:c.End]
	wantCode(t, b, m, src[:o.Start]+closeTok+src[o.End:c.Start]+open+src[c.End:], CodeOrder)
	wantCode(t, b, m, src+open+closeTok, CodeDuplicated)
	return 1
}

// Atoms may move (word order differs between languages): the shuffle of tokens is valid, a broken pair is not.
func mutateOrder(t *testing.T, b Block, m Mode, seed int64) int {
	toks, _ := Scan(b.Source)
	var atoms []string
	for _, k := range toks {
		if k.Role == Atom {
			atoms = append(atoms, b.Source[k.Start:k.End])
		}
	}
	if len(atoms) < 2 {
		return 0
	}
	rand.New(rand.NewSource(seed)).Shuffle(len(atoms), func(i, j int) { atoms[i], atoms[j] = atoms[j], atoms[i] })
	runs := make([]string, 0)
	for _, k := range toks {
		if k.Role != Atom {
			runs = append(runs, b.Source[k.Start:k.End])
		}
	}
	if len(runs) == 0 {
		if err := Validate(b, m, " "+strings.Join(atoms, " x ")); err != nil {
			t.Fatalf("shuffled atoms rejected: %v", err)
		}
	}
	return 1
}
