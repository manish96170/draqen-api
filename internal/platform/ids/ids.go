package ids

import (
	crand "crypto/rand"
	"encoding/binary"
	"math/rand"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

const maxSeq = 0xfff

// gen builds UUIDv7: 48-bit ms timestamp, 12-bit counter, 62 random bits.
// The counter keeps ids strictly increasing inside one process even within a millisecond.
type gen struct {
	mu   sync.Mutex
	now  func() time.Time
	fill func([]byte)
	ms   int64
	seq  uint16
}

var std = &gen{now: clock.System().Now, fill: func(b []byte) { _, _ = crand.Read(b) }}

// New returns a UUIDv7, monotonic within a process.
func New() uuid.UUID { return std.next() }

// NewAt returns a UUIDv7 for t (tests, timer events with IK T). It does not touch the monotonic state.
func NewAt(t time.Time) uuid.UUID {
	var r [10]byte
	_, _ = crand.Read(r[:])
	return build(t.UnixMilli(), binary.BigEndian.Uint16(r[:2])&maxSeq, r[2:])
}

// Seeded returns a deterministic generator (testkit): same seed and clock readings give the same ids.
func Seeded(seed int64, clk clock.Clock) func() uuid.UUID {
	rng := rand.New(rand.NewSource(seed)) //nolint:gosec // G404: not security sensitive: jitter or deterministic seeded test ids
	g := &gen{now: clk.Now, fill: func(b []byte) { _, _ = rng.Read(b) }}
	return g.next
}

func (g *gen) next() uuid.UUID {
	g.mu.Lock()
	defer g.mu.Unlock()
	var r [10]byte
	g.fill(r[:])
	ms := g.now().UnixMilli()
	if ms > g.ms {
		g.ms = ms
		g.seq = binary.BigEndian.Uint16(r[:2]) & 0x7ff
	} else if g.seq >= maxSeq {
		g.ms++
		g.seq = 0
	} else {
		g.seq++
	}
	return build(g.ms, g.seq, r[2:])
}

func build(ms int64, seq uint16, r []byte) uuid.UUID {
	var u uuid.UUID
	u[0], u[1], u[2], u[3], u[4], u[5] = byte(ms>>40), byte(ms>>32), byte(ms>>24), byte(ms>>16), byte(ms>>8), byte(ms) //nolint:gosec // G115: value range is bounded by construction (masked, clamped or hashed)
	u[6] = 0x70 | byte(seq>>8)
	u[7] = byte(seq) //nolint:gosec // G115: value range is bounded by construction (masked, clamped or hashed)
	copy(u[8:], r)
	u[8] = 0x80 | u[8]&0x3f
	return u
}
