package translation

import (
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/translation/glossary"
	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/segment"
)

var errPanic = errors.New("translation: provider adapter panicked")

// safeOne turns a panic of an adapter into a failed segment, so the reservations are still settled.
func (j *job) safeOne(ctx context.Context, st *state, i int) (out seg) {
	defer func() {
		if recover() != nil {
			out = seg{done: true, failed: true, err: errPanic, text: j.exs[j.mode].Blocks[i].Source}
		}
	}()
	return j.translateOne(ctx, st, i)
}

// translateOne tries the providers in chain order for one block. A provider error moves on to the next provider; a damaged translation
// is the segment's own failure (RULE-14) and is not retried elsewhere.
func (j *job) translateOne(ctx context.Context, st *state, i int) seg {
	final := j.exs[j.mode].Blocks[i]
	in := glossary.Input{Source: j.src, Target: j.tgt, Auto: j.gl.Auto, Rules: j.gl.Rules, Mode: j.mode, Block: final}
	if j.ci.skipProvider {
		o, err := glossary.TranslateSegment(ctx, identity{}, in)
		return j.fromOutcome(final, ProviderRef{}, final, o, err)
	}
	last := ErrProviderUnavail
	for _, r := range j.refs {
		if ctx.Err() != nil {
			break
		}
		in.Mode = modeOf(r)
		in.Block = j.exs[in.Mode].Blocks[i]
		rt := &router{st: st, ref: r, policy: providers.Policy{ExternalAllowed: j.set.ExternalAllowed}}
		o, err := glossary.TranslateSegment(ctx, rt, in)
		if err != nil {
			last = err
			continue
		}
		return j.fromOutcome(final, r, in.Block, o, nil)
	}
	return seg{done: true, failed: true, err: last, text: final.Source}
}

// fromOutcome turns the outcome of one provider into the state of the block, in the markup mode of the job.
func (j *job) fromOutcome(final segment.Block, r ProviderRef, b segment.Block, o glossary.Outcome, err error) seg {
	if err != nil {
		return seg{done: true, failed: true, err: err, text: final.Source}
	}
	s := seg{done: true, provider: r.Budget.ID, applied: o.Applied, entry: j.entryFor(r, b, o)}
	if o.Failed {
		s.failed, s.text = true, final.Source
		return s
	}
	s.text, s.dropped = convertMode(o.Text, modeOf(r), j.mode), !o.GlossaryApplied
	return s
}
