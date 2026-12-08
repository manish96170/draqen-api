//go:build dbtest

package store_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/translation"
)

func TestPgCacheRoundTrip(t *testing.T) {
	c, _ := newPgCache(t)
	if err := c.Put(bg, wsA, []translation.CacheEntry{entry(1, true, "hola \u27e6p1\u27e7")}); err != nil {
		t.Fatal(err)
	}
	got, err := c.GetMany(bg, wsA, [][32]byte{key(1), key(2)}, 90)
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	e := got[key(1)]
	if e.TranslatedText != "hola \u27e6p1\u27e7" || e.GlossaryVersions["g1"] != 4 || !e.GlossaryApplied || e.SegmentKind != "run" || e.Chars != 13 ||
		e.Provider != "p1" || e.SourceLang != "en" || e.TargetLang != "es" || string(e.AppliedTerms) == "" {
		t.Fatalf("%+v", e)
	}
}

func TestPgCacheTenantIsolation(t *testing.T) {
	c, h := newPgCache(t)
	_ = c.Put(bg, wsA, []translation.CacheEntry{entry(1, true, "A")})
	if got, _ := c.GetMany(bg, wsB, [][32]byte{key(1)}, 90); len(got) != 0 {
		t.Fatalf("B read A: %v", got)
	}
	if n := scalar(t, h, wsB, "SELECT count(*) FROM translation_cache"); n != 0 {
		t.Fatalf("RLS leaked %d rows to B", n)
	}
	_ = c.Put(bg, wsB, []translation.CacheEntry{entry(1, true, "B")})
	if got, _ := c.GetMany(bg, wsA, [][32]byte{key(1)}, 90); got[key(1)].TranslatedText != "A" {
		t.Fatalf("same key in B replaced A's row: %v", got)
	}
	if n, _ := c.Purge(bg, wsB, 0, 100); n != 1 || scalar(t, h, wsA, "SELECT count(*) FROM translation_cache") != 1 {
		t.Fatalf("purge of B touched A (purged %d)", n)
	}
}

func TestPgCacheMarkerIsNotFinal(t *testing.T) {
	c, _ := newPgCache(t)
	_ = c.Put(bg, wsA, []translation.CacheEntry{entry(1, false, "plain")})
	_ = c.Put(bg, wsA, []translation.CacheEntry{entry(1, true, "glossary")})
	_ = c.Put(bg, wsA, []translation.CacheEntry{entry(1, false, "downgrade")})
	got, _ := c.GetMany(bg, wsA, [][32]byte{key(1)}, 90)
	if !got[key(1)].Final() || got[key(1)].TranslatedText != "glossary" {
		t.Fatalf("%+v", got[key(1)])
	}
}

func TestPgCacheBatchOf200AndLimit(t *testing.T) {
	c, _ := newPgCache(t)
	var es []translation.CacheEntry
	var keys [][32]byte
	for i := 0; i < 200; i++ {
		es, keys = append(es, entry(i, true, "t")), append(keys, key(i))
	}
	if err := c.Put(bg, wsA, es); err != nil {
		t.Fatal(err)
	}
	if got, err := c.GetMany(bg, wsA, keys, 90); err != nil || len(got) != 200 {
		t.Fatalf("%d %v", len(got), err)
	}
	if _, err := c.GetMany(bg, wsA, append(keys, key(999)), 90); err == nil {
		t.Fatal("201 keys accepted")
	}
}

func TestPgCacheTTLTouchAndPurge(t *testing.T) {
	c, h := newPgCache(t)
	_ = c.Put(bg, wsA, []translation.CacheEntry{entry(1, true, "old"), entry(2, true, "fresh")})
	exec(t, h, wsA, "UPDATE translation_cache SET last_hit_at = now() - interval '40 days'")
	if got, _ := c.GetMany(bg, wsA, [][32]byte{key(1), key(2)}, 30); len(got) != 0 {
		t.Fatal("idle entries served")
	}
	if err := c.Touch(bg, wsA, map[[32]byte]int{key(2): 3}); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.GetMany(bg, wsA, [][32]byte{key(1), key(2)}, 30); len(got) != 1 {
		t.Fatalf("touch must refresh the idle time: %v", got)
	}
	k2 := key(2)
	if n := scalar(t, h, wsA, "SELECT hits FROM translation_cache WHERE key = $1", k2[:]); n != 3 {
		t.Fatalf("hits = %d", n)
	}
	if n, err := c.Purge(bg, wsA, 30, 100); err != nil || n != 1 {
		t.Fatalf("purged %d %v", n, err)
	}
	if n, _ := c.Purge(bg, wsA, 0, 100); n != 1 {
		t.Fatalf("idleDays 0 purges everything, got %d", n)
	}
}
