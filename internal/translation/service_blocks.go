package translation

import (
	"context"
	"encoding/json"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/translation/glossary"
	"github.com/manish96170/draqen-api/internal/translation/segment"
)

// seg is the state of one block of the final extraction. text is in the markup mode of the job, with the p and r tokens still in it.
type seg struct {
	text     string
	done     bool
	skip     bool // nothing to translate (no word outside the tokens)
	hit      bool
	failed   bool
	dropped  bool // a glossary term was dropped by the retry
	provider string
	applied  []glossary.AppliedTerm
	chars    int
	entry    *CacheEntry
	err      error
}

// cachedTerm is the stored form of an applied term.
type cachedTerm struct {
	Entry  uuid.UUID `json:"entry"`
	Status string    `json:"status"`
	Source string    `json:"source"`
	Target string    `json:"target,omitempty"`
}

func encodeTerms(ts []glossary.AppliedTerm) json.RawMessage {
	out := make([]cachedTerm, 0, len(ts))
	for _, t := range ts {
		out = append(out, cachedTerm{t.EntryID, t.Status, t.Source, t.Target})
	}
	b, _ := json.Marshal(out)
	return b
}

func decodeTerms(raw json.RawMessage) []glossary.AppliedTerm {
	var in []cachedTerm
	if len(raw) == 0 || json.Unmarshal(raw, &in) != nil {
		return nil
	}
	out := make([]glossary.AppliedTerm, 0, len(in))
	for _, t := range in {
		out = append(out, glossary.AppliedTerm{EntryID: t.Entry, Status: t.Status, Source: t.Source, Target: t.Target})
	}
	return out
}

// cacheKey is the key of block b (extracted in the mode of r) for provider r (F24 8.6).
func (j *job) cacheKey(r ProviderRef, b segment.Block) ([32]byte, error) {
	src := j.src
	if src == "" {
		src = "auto"
	}
	return CacheKey(KeyInput{SourceHash: SourceHash(b.Source), SourceLang: src, TargetLang: j.tgt, ProviderKind: string(r.Kind),
		ProviderID: r.Budget.ID, Engine: r.Engine, Glossaries: j.gl.Versions, Markup: string(r.Caps.Markup)})
}

// entryFor builds the cache entry of one outcome of provider r. A failed outcome is stored as a glossary_applied=false marker so the
// same text is not retried until the glossary version changes (RULE-15).
func (j *job) entryFor(r ProviderRef, b segment.Block, o glossary.Outcome) *CacheEntry {
	k, err := j.cacheKey(r, b)
	if err != nil || o.Skipped {
		return nil
	}
	e := &CacheEntry{Key: k, SourceLang: j.src, TargetLang: j.tgt, Provider: r.Budget.ID, TranslatedText: o.Text,
		AppliedTerms: encodeTerms(o.Applied), GlossaryVersions: j.gl.Versions, GlossaryApplied: !o.Failed, SegmentKind: KindBlock,
		Chars: utf8.RuneCountInString(b.Source)}
	if e.SourceLang == "" {
		e.SourceLang = "auto"
	}
	if o.Failed {
		e.TranslatedText = b.Source
	}
	return e
}

// lookup serves blocks from the cache (F24 8.2 step 6): one batched read for every eligible provider's key. The first provider in chain
// order that has a valid entry wins; a failure marker makes the block failed without a provider call. A cache error is a miss.
func (j *job) lookup(ctx context.Context, ex *segment.Extraction, segs []seg) {
	if j.set.CacheIdleDays <= 0 || j.ci.skipProvider {
		return
	}
	type cand struct {
		i   int
		ref ProviderRef
		key [32]byte
	}
	var cands []cand
	var keys [][32]byte
	for _, r := range j.refs {
		rex := j.exs[modeOf(r)]
		for i, b := range rex.Blocks {
			if k, err := j.cacheKey(r, b); err == nil && !segs[i].skip {
				cands, keys = append(cands, cand{i, r, k}), append(keys, k)
			}
		}
	}
	got, err := j.s.d.Cache.Get(ctx, j.ws, j.set.CacheIdleDays, keys)
	if err != nil {
		j.s.degraded.Add(1)
		return
	}
	for _, c := range cands {
		if e, ok := got[c.key]; ok && !segs[c.i].done {
			j.useEntry(ex, segs, c.i, c.ref, e)
		}
	}
}

func (j *job) useEntry(ex *segment.Extraction, segs []seg, i int, r ProviderRef, e CacheEntry) {
	s := seg{done: true, hit: true, provider: e.Provider, chars: e.Chars}
	if !e.Final() {
		s.failed, s.text = true, ex.Blocks[i].Source
		segs[i] = s
		return
	}
	text := convertMode(e.TranslatedText, modeOf(r), j.mode)
	if ex.ValidateBlock(i, text) != nil {
		return
	}
	s.text, s.applied = text, decodeTerms(e.AppliedTerms)
	for _, t := range s.applied {
		s.dropped = s.dropped || t.Status == glossary.StatusDroppedRetry
	}
	segs[i] = s
}
