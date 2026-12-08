package translation

import (
	"encoding/hex"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

type hitRow struct {
	ws  uuid.UUID
	key [32]byte
	n   int
}

// hitBuffer collects hit counts off the request path (RULE-19); Cache.FlushHits writes them in batches.
type hitBuffer struct {
	mu      sync.Mutex
	rows    map[string]hitRow
	order   []string
	max     int
	dropped int64
}

// MaxBufferedHits bounds the hit counters held while the store is down; the oldest are dropped (counters are statistics, not state).
const MaxBufferedHits = 10000

func newHitBuffer() *hitBuffer { return &hitBuffer{rows: map[string]hitRow{}, max: MaxBufferedHits} }

func hitKey(ws uuid.UUID, k [32]byte) string {
	return tenantcache.Key(ws, "trhit", hex.EncodeToString(k[:]))
}

func (b *hitBuffer) add(ws uuid.UUID, k [32]byte, n int) {
	id := hitKey(ws, k)
	if tenantcache.Guard(id) != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	r, seen := b.rows[id]
	if !seen {
		b.order = append(b.order, id)
		for len(b.order) > b.max {
			delete(b.rows, b.order[0])
			b.order = b.order[1:]
			b.dropped++
		}
	}
	r.ws, r.key, r.n = ws, k, r.n+n
	b.rows[id] = r
}

// drain empties the buffer and groups the counts by workspace.
func (b *hitBuffer) drain() map[uuid.UUID]map[[32]byte]int {
	b.mu.Lock()
	rows := b.rows
	b.rows, b.order = map[string]hitRow{}, nil
	b.mu.Unlock()
	out := map[uuid.UUID]map[[32]byte]int{}
	for _, r := range rows {
		if out[r.ws] == nil {
			out[r.ws] = map[[32]byte]int{}
		}
		out[r.ws][r.key] += r.n
	}
	return out
}
