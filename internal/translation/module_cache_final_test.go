package translation_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/translation"
)

// RULE-15: a glossary_applied=false outcome is cached so the text is not retried, but it is never final.
func TestUnappliedGlossaryEntryIsNotFinal(t *testing.T) {
	c, _, _, _ := newCache(t)
	_, _ = c.Put(ctx, wsA, 90, []translation.CacheEntry{entry(1, false, "plain")})
	got, _ := c.Get(ctx, wsA, 90, [][32]byte{k(1)})
	if e, ok := got[k(1)]; !ok || e.Final() {
		t.Fatalf("marker must be returned and not final: %+v %v", e, ok)
	}
	_, _ = c.Put(ctx, wsA, 90, []translation.CacheEntry{entry(1, true, "glossary")})
	if got, _ = c.Get(ctx, wsA, 90, [][32]byte{k(1)}); !got[k(1)].Final() || got[k(1)].TranslatedText != "glossary" {
		t.Fatalf("a later success must replace the marker: %+v", got[k(1)])
	}
	_, _ = c.Put(ctx, wsA, 90, []translation.CacheEntry{entry(1, false, "downgraded")})
	if got, _ = c.Get(ctx, wsA, 90, [][32]byte{k(1)}); got[k(1)].TranslatedText != "glossary" {
		t.Fatalf("a marker must never replace a final entry: %+v", got[k(1)])
	}
}

func TestPutMergesDuplicateKeysFinalWins(t *testing.T) {
	c, _, _, _ := newCache(t)
	n, err := c.Put(ctx, wsA, 90, []translation.CacheEntry{entry(1, true, "final"), entry(1, false, "marker")})
	got, _ := c.Get(ctx, wsA, 90, [][32]byte{k(1)})
	if err != nil || n != 1 || got[k(1)].TranslatedText != "final" {
		t.Fatalf("n=%d err=%v got=%+v", n, err, got[k(1)])
	}
}

func TestHitCountersAreBufferedAndFlushedInBatches(t *testing.T) {
	c, mem, _, cs := newCache(t)
	var keys [][32]byte
	var es []translation.CacheEntry
	for i := 0; i < 450; i++ {
		keys, es = append(keys, k(i)), append(es, entry(i, true, "t"))
	}
	_, _ = c.Put(ctx, wsA, 90, es)
	_, _ = c.Get(ctx, wsA, 90, keys)
	_, _ = c.Get(ctx, wsA, 90, keys[:10])
	if mem.Hits(wsA, k(0)) != 0 {
		t.Fatal("hit counters written in the request path")
	}
	if err := c.FlushHits(ctx); err != nil {
		t.Fatal(err)
	}
	if cs.touches != 3 || mem.Hits(wsA, k(0)) != 2 || mem.Hits(wsA, k(300)) != 1 {
		t.Fatalf("touches=%d hits0=%d hits300=%d", cs.touches, mem.Hits(wsA, k(0)), mem.Hits(wsA, k(300)))
	}
}
