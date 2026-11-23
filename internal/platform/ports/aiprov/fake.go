package aiprov

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"math"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// Fake is a deterministic, goroutine-safe Provider. Complete echoes the last user message (as {"echo": ...} in JSON mode), cut to MaxTokens*4
// bytes with FinishLength; tokens are bytes/4 rounded up. Embed derives a unit-length vector of the configured dimension from the input hash.
type Fake struct {
	mu       sync.Mutex
	dim      int
	probeErr error
}

var _ Provider = (*Fake)(nil)

// NewFake returns a Fake with embedding dimension dim (1 to 4096).
func NewFake(dim int) (*Fake, error) {
	if dim < 1 || dim > 4096 {
		return nil, bad("NewFake", "dimension out of range")
	}
	return &Fake{dim: dim}, nil
}

func (*Fake) Provider() string { return "fake" }

func (*Fake) Caps() ports.Caps { return ports.NewCaps(nil, nil) }

func (f *Fake) Probe(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.probeErr
}

// SetProbeError makes Probe return err (nil clears it).
func (f *Fake) SetProbeError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probeErr = err
}

// String and GoString keep nothing sensitive in logs.
func (*Fake) String() string   { return "aiprov.Fake" }
func (*Fake) GoString() string { return "aiprov.Fake" }

func ctxErr(ctx context.Context, op string) error {
	if err := ctx.Err(); err != nil {
		return &ports.Error{Kind: ports.KindTimeout, Port: "aiprov", Op: op, Cause: err}
	}
	return nil
}

func tokens(n int) int { return (n + 3) / 4 }

func (f *Fake) Complete(ctx context.Context, r CompleteReq) (CompleteResp, error) {
	if err := ctxErr(ctx, "Complete"); err != nil {
		return CompleteResp{}, err
	}
	if err := ValidateComplete(r); err != nil {
		return CompleteResp{}, err
	}
	in := 0
	for _, m := range r.Messages {
		in += len(m.Content)
	}
	text, reason := r.Messages[len(r.Messages)-1].Content, FinishStop
	if len(text) > r.MaxTokens*4 {
		text, reason = text[:r.MaxTokens*4], FinishLength
	}
	if r.JSON {
		b, _ := json.Marshal(map[string]string{"echo": text})
		text = string(b)
	}
	return CompleteResp{Text: text, FinishReason: reason, InputTokens: tokens(in), OutputTokens: tokens(len(text))}, nil
}

func (f *Fake) Embed(ctx context.Context, model string, inputs []string) ([][]float32, error) {
	if err := ctxErr(ctx, "Embed"); err != nil {
		return nil, err
	}
	if err := ValidateEmbed(model, inputs); err != nil {
		return nil, err
	}
	out := make([][]float32, len(inputs))
	for i, in := range inputs {
		out[i] = f.vector(model, in)
	}
	return out, nil
}

func (f *Fake) vector(model, in string) []float32 {
	v := make([]float32, f.dim)
	var norm float64
	for i := range v {
		h := sha256.Sum256([]byte(model + "\x00" + in + "\x00" + string(rune(i))))
		v[i] = float32(int32(binary.BigEndian.Uint32(h[:4]))) / float32(math.MaxInt32)
		norm += float64(v[i]) * float64(v[i])
	}
	for i := range v {
		v[i] = float32(float64(v[i]) / math.Sqrt(norm))
	}
	return v
}
