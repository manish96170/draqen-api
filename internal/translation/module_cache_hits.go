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
	mu   sync.Mutex
	rows map[string]hitRow
}

func newHitBuffer() *hitBuffer { return &hitBuffer{rows: map[string]hitRow{}} }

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
	r := b.rows[id]
	r.ws, r.key, r.n = ws, k, r.n+n
	b.rows[id] = r
}

// drain empties the buffer and groups the counts by workspace.
func (b *hitBuffer) drain() map[uuid.UUID]map[[32]byte]int {
	b.mu.Lock()
	rows := b.rows
	b.rows = map[string]hitRow{}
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
