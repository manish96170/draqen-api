package segment

import "strings"

// builder assembles the Source string of one block.
type builder struct {
	err error
	opt Options
	sb  strings.Builder
	blk Block
}

func newBuilder(o Options) *builder {
	return &builder{opt: o, blk: Block{Atoms: map[int]Held{}, Runs: map[int]Run{}}}
}

func (b *builder) id() int {
	n := b.blk.NextID
	b.blk.NextID++
	return n
}

func (b *builder) token(k Kind, n int) {
	s, _ := Render(b.opt.Mode, k, n)
	b.sb.WriteString(s)
}

func (b *builder) hold(h Held) {
	n := b.id()
	b.blk.Atoms[n] = h
	b.token(KindProtected, n)
}

// run writes text (with its marks) as a run, or as bare text when there are no marks.
func (b *builder) run(text string, marks []any) {
	if text == "" {
		return
	}
	if len(marks) == 0 {
		b.text(text, nil)
		return
	}
	n := b.id()
	b.blk.Runs[n] = Run{Marks: marks}
	b.token(KindRun, n)
	b.text(text, marks)
	b.sb.WriteString(RenderClose(b.opt.Mode, n))
}

func (b *builder) text(text string, marks []any) {
	pos := 0
	plain := func(s string) {
		b.sb.WriteString(EscapeText(b.opt.Mode, s))
		b.blk.Translatable = b.blk.Translatable || hasWord(s)
	}
	if len(text) > MaxScanBytes && b.err == nil {
		b.err = &Error{Code: CodeTooLarge}
	}
	if b.err != nil {
		return
	}
	spans, err := protectedSpans(text, b.opt)
	if err != nil {
		if b.err == nil {
			b.err = err
		}
		return
	}
	for _, sp := range spans {
		plain(text[pos:sp.s])
		b.hold(Held{Text: text[sp.s:sp.e], Marks: marks})
		pos = sp.e
	}
	plain(text[pos:])
}

// finish checks the block against the scanner: every token of Source must be one of ours and each exactly as built. A
// text that could forge a token is a collision and fails here instead of reaching a provider.
func (b *builder) finish() (Block, error) {
	if b.err != nil {
		return Block{}, b.err
	}
	b.blk.Source = b.sb.String()
	if err := b.selfCheck(); err != nil {
		return Block{}, err
	}
	return b.blk, nil
}

func (b *builder) selfCheck() error {
	toks, err := Scan(b.blk.Source)
	if err != nil {
		return &Error{Code: CodeTooLarge}
	}
	want := len(b.blk.Atoms) + 2*len(b.blk.Runs)
	if len(toks) != want {
		return &Error{Code: CodeCollision}
	}
	for _, t := range toks {
		_, p := b.blk.Atoms[t.N]
		_, r := b.blk.Runs[t.N]
		if !t.Valid || (t.Kind == KindProtected && !p) || (t.Kind == KindRun && !r && t.N >= 0) ||
			(t.Kind != KindProtected && t.Kind != KindRun) {
			return &Error{Code: CodeCollision}
		}
	}
	return nil
}
