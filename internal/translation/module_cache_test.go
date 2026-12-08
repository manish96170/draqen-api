package translation_test

import (
	"context"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/translation"
	"github.com/manish96170/draqen-api/internal/translation/store"
)

var (
	ctx = context.Background()
	wsA = uuid.MustParse("0000000a-0000-4000-8000-000000000001")
	wsB = uuid.MustParse("0000000b-0000-4000-8000-000000000002")
	t0  = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
)

func k(i int) [32]byte {
	var b [32]byte
	binary.BigEndian.PutUint32(b[:], uint32(i))
	return b
}

func entry(i int, applied bool, text string) translation.CacheEntry {
	return translation.CacheEntry{Key: k(i), SourceLang: "en", TargetLang: "es", Provider: "p", TranslatedText: text,
		GlossaryVersions: map[string]int{"g": 1}, GlossaryApplied: applied, SegmentKind: translation.KindBlock, Chars: len(text)}
}

// countingStore counts store calls and the largest batch.
type countingStore struct {
	translation.CacheStore
	gets, touches, maxBatch int
}

func (c *countingStore) GetMany(ctx context.Context, ws uuid.UUID, keys [][32]byte, d int) (map[[32]byte]translation.CacheEntry, error) {
	c.gets++
	c.maxBatch = max(c.maxBatch, len(keys))
	return c.CacheStore.GetMany(ctx, ws, keys, d)
}

func (c *countingStore) Touch(ctx context.Context, ws uuid.UUID, h map[[32]byte]int) error {
	c.touches++
	c.maxBatch = max(c.maxBatch, len(h))
	return c.CacheStore.Touch(ctx, ws, h)
}

func newCache(t *testing.T) (*translation.Cache, *store.MemCache, *clock.FakeClock, *countingStore) {
	t.Helper()
	clk := clock.Fake(t0)
	mem := store.NewMemCache(clk)
	cs := &countingStore{CacheStore: mem}
	c, err := translation.NewCache(cs, translation.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	return c, mem, clk, cs
}

func TestBatchGetOf200AndMoreUsesBoundedCalls(t *testing.T) {
	c, _, _, cs := newCache(t)
	var es []translation.CacheEntry
	var keys [][32]byte
	for i := 0; i < 450; i++ {
		es, keys = append(es, entry(i, true, "t")), append(keys, k(i))
	}
	if n, err := c.Put(ctx, wsA, 90, es); err != nil || n != 450 {
		t.Fatalf("put = %d, %v", n, err)
	}
	cs.gets = 0
	got, err := c.Get(ctx, wsA, 90, keys[:200])
	if err != nil || len(got) != 200 || cs.gets != 1 {
		t.Fatalf("200 keys: %d entries, %d calls, %v", len(got), cs.gets, err)
	}
	cs.gets = 0
	if got, _ = c.Get(ctx, wsA, 90, append(keys, keys[0])); len(got) != 450 || cs.gets != 3 || cs.maxBatch > translation.MaxBatch {
		t.Fatalf("450 keys: %d entries, %d calls, max batch %d", len(got), cs.gets, cs.maxBatch)
	}
}

func TestTenantIsolation(t *testing.T) {
	c, _, _, _ := newCache(t)
	_, _ = c.Put(ctx, wsA, 90, []translation.CacheEntry{entry(1, true, "A")})
	if got, _ := c.Get(ctx, wsB, 90, [][32]byte{k(1)}); len(got) != 0 {
		t.Fatalf("workspace B read A's entry: %v", got)
	}
	_, _ = c.Put(ctx, wsB, 90, []translation.CacheEntry{entry(1, true, "B")})
	if got, _ := c.Get(ctx, wsA, 90, [][32]byte{k(1)}); got[k(1)].TranslatedText != "A" {
		t.Fatalf("A's entry was replaced: %v", got)
	}
}

func TestIdleDaysZeroDisablesReadAndWrite(t *testing.T) {
	c, mem, _, _ := newCache(t)
	if n, _ := c.Put(ctx, wsA, 0, []translation.CacheEntry{entry(1, true, "x")}); n != 0 {
		t.Fatal("wrote with the cache off")
	}
	_ = mem.Put(ctx, wsA, []translation.CacheEntry{entry(2, true, "x")})
	if got, _ := c.Get(ctx, wsA, 0, [][32]byte{k(2)}); len(got) != 0 {
		t.Fatal("read with the cache off")
	}
}

func TestIdleEntriesExpireAndPurge(t *testing.T) {
	c, _, clk, _ := newCache(t)
	_, _ = c.Put(ctx, wsA, 30, []translation.CacheEntry{entry(1, true, "x"), entry(2, true, "y")})
	clk.Advance(29 * 24 * time.Hour)
	if got, _ := c.Get(ctx, wsA, 30, [][32]byte{k(1)}); len(got) != 1 {
		t.Fatal("entry expired too early")
	}
	if err := c.FlushHits(ctx); err != nil {
		t.Fatal(err)
	}
	clk.Advance(2 * 24 * time.Hour)
	got, _ := c.Get(ctx, wsA, 30, [][32]byte{k(1), k(2)})
	if len(got) != 1 || got[k(1)].TranslatedText != "x" {
		t.Fatalf("hit refreshes the idle time, an untouched entry expires: %v", got)
	}
	if n, _ := c.Purge(ctx, wsB, 30, 100); n != 0 {
		t.Fatal("purge of B touched A")
	}
	if n, _ := c.Purge(ctx, wsA, 30, 100); n != 1 {
		t.Fatalf("purged %d, want the one idle entry", n)
	}
}

func TestSizeCapsSkipOversizeEntries(t *testing.T) {
	c, _, _, _ := newCache(t)
	big := entry(2, true, strings.Repeat("x", translation.DefaultLimits.MaxTextBytes+1))
	terms := entry(3, true, "ok")
	terms.AppliedTerms = []byte(strings.Repeat("a", translation.DefaultLimits.MaxTermsBytes+1))
	n, err := c.Put(ctx, wsA, 90, []translation.CacheEntry{entry(1, true, "ok"), big, terms, entry(4, true, "")})
	if err != nil || n != 1 {
		t.Fatalf("stored %d, %v", n, err)
	}
}
