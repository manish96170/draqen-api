package translation

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
)

// ErrBadPurge is returned for a negative idle time or a limit below 1.
var ErrBadPurge = errors.New("translation: purge needs idleDays >= 0 and limit >= 1")

// MaxBatch is the most keys one store call carries (F24 8.6: a 200-key batch get, hit counters in batches of 200).
const MaxBatch = 200

// Segment kinds of translation_cache.segment_kind.
const (
	KindBlock = "block"
	KindRun   = "run"
)

// CacheEntry is one cached segment translation. TranslatedText still holds the p and r tokens; the source text is never stored (RULE-20).
// GlossaryApplied=false marks a failed-validation outcome (RULE-15): it is returned so the segment is not retried, but it is not final.
type CacheEntry struct {
	Key              [32]byte
	SourceLang       string
	TargetLang       string
	Provider         string
	TranslatedText   string
	AppliedTerms     json.RawMessage
	GlossaryVersions map[string]int
	GlossaryApplied  bool
	SegmentKind      string
	Chars            int
}

// Final reports whether the entry may be served as the result: a GlossaryApplied=false entry never is.
func (e CacheEntry) Final() bool { return e.GlossaryApplied }

// CacheStore is the storage behind Cache. Every method is scoped to one workspace and runs in that tenant's context.
type CacheStore interface {
	// GetMany returns the entries among keys (at most MaxBatch) not idle for idleDays or longer.
	GetMany(ctx context.Context, ws uuid.UUID, keys [][32]byte, idleDays int) (map[[32]byte]CacheEntry, error)
	// Put inserts entries (at most MaxBatch, distinct keys). An existing entry is replaced only while it is a glossary_applied=false marker.
	Put(ctx context.Context, ws uuid.UUID, entries []CacheEntry) error
	// Touch adds hit counts and refreshes last_hit_at of the keys (at most MaxBatch).
	Touch(ctx context.Context, ws uuid.UUID, hits map[[32]byte]int) error
	// Purge deletes up to limit entries idle for idleDays or longer (0 = all) and returns the count.
	Purge(ctx context.Context, ws uuid.UUID, idleDays, limit int) (int, error)
}

// Limits bound what one entry may hold; larger entries are skipped, never truncated.
type Limits struct {
	MaxTextBytes  int
	MaxTermsBytes int
}

// DefaultLimits are the caps of NewCache.
var DefaultLimits = Limits{MaxTextBytes: 64 << 10, MaxTermsBytes: 16 << 10}

func (l Limits) fits(e CacheEntry) bool {
	return len(e.TranslatedText) <= l.MaxTextBytes && len(e.AppliedTerms) <= l.MaxTermsBytes
}
