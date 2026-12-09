package translation

import (
	"context"
	"fmt"

	"github.com/manish96170/draqen-api/internal/translation/glossary"
	"github.com/manish96170/draqen-api/internal/translation/segment"
)

// putEntries writes the new outcomes in one batched upsert (F24 8.6). A cache error is not an error of the translation.
func (j *job) putEntries(ctx context.Context, segs []seg) {
	if j.set.CacheIdleDays <= 0 || j.ci.skipProvider || ctx.Err() != nil {
		return
	}
	var es []CacheEntry
	for _, s := range segs {
		if s.entry != nil {
			es = append(es, *s.entry)
		}
	}
	if len(es) == 0 {
		return
	}
	if _, err := j.s.d.Cache.Put(ctx, j.ws, j.set.CacheIdleDays, es); err != nil {
		j.s.degraded.Add(1)
	}
}

// recordHits rolls the cache-served blocks up per provider (no reservation, never refused).
func (j *job) recordHits(ctx context.Context, segs []seg) {
	type tally struct {
		n     int
		chars int64
	}
	by := map[string]*tally{}
	for _, s := range segs {
		if !s.hit || s.provider == "" {
			continue
		}
		if by[s.provider] == nil {
			by[s.provider] = &tally{}
		}
		by[s.provider].n++
		by[s.provider].chars += int64(s.chars)
	}
	ctx = context.WithoutCancel(ctx)
	for p, t := range by {
		if err := j.s.d.Budget.RecordHits(ctx, j.ws, p, j.ci.requestID, t.n, t.chars); err != nil {
			j.s.degraded.Add(1)
		}
	}
}

// failure decides whether the call fails as a whole. A refusal by a cap fails it when any block was left untranslated for want of a
// provider (RULE-6: before any provider call, never as a "could not translate" block). Otherwise it fails when every translatable block
// failed because no provider served it (RULE-5); any other mix is a partial result with the failed blocks flagged.
func (j *job) failure(st *state, segs []seg) error {
	total, byProvider := 0, 0
	for _, s := range segs {
		if s.skip {
			continue
		}
		total++
		if s.failed && s.err != nil {
			byProvider++
		}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	switch {
	case byProvider == 0:
		return nil
	case st.capErr != nil:
		return st.capErr
	case byProvider < total:
		return nil
	case st.hardErr != nil:
		return st.hardErr
	case st.quota:
		return fmt.Errorf("%w: %w", ErrProviderUnavail, errQuota)
	case st.timeout:
		return fmt.Errorf("%w: %w", ErrProviderUnavail, errTimeout)
	}
	return ErrProviderUnavail
}

// assemble rebuilds the doc and fills the result (F24 8.2 step 9). A failed block keeps its source text (segment_failed).
func (j *job) assemble(ex *segment.Extraction, segs []seg, st *state) (Result, error) {
	texts := make([]string, len(segs))
	r := Result{SourceLang: j.src, TargetLang: j.tgt, GlossaryApplied: true, BilledChars: st.total()}
	r.Segments.Total = len(segs)
	translatable, hits := 0, 0
	var all []glossary.AppliedTerm
	for i, s := range segs {
		texts[i] = s.text
		if s.skip {
			continue
		}
		translatable++
		r.GlossaryApplied = r.GlossaryApplied && !s.failed && !s.dropped
		if r.Provider == "" {
			r.Provider = s.provider
		}
		if s.hit {
			hits++
		}
		if s.failed {
			r.Segments.Failed++
		}
		all = append(all, s.applied...)
	}
	r.Segments.Cached = hits
	r.CacheHit = translatable > 0 && hits == translatable
	r.AppliedTerms = j.report(all)
	out, err := segment.Rebuild(ex, texts)
	if err != nil {
		return Result{}, fmt.Errorf("translation: rebuild: %w", err)
	}
	if len(j.ci.doc) == 0 {
		r.Text = docText(out)
		return r, nil
	}
	r.Doc = out
	return r, nil
}
