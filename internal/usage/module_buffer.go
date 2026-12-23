package usage

import (
	"encoding/binary"
	"math"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// metricKinds is the allow-list of usage_counters.metric (platform migration 0300 check); true = gauge. Anything else is refused at Add.
var metricKinds = map[string]bool{
	"rule_evaluations": false, "translation_chars": false, "ai_tokens_in": false, "ai_tokens_out": false, "api_requests": false,
	"api_cost": false, "webhook_deliveries": false, "emails_sent": false, "export_bytes": false, "issues_created": false,
	"storage_bytes": true, "seats_active": true, "seats_billed": true, "issues_active": true, "teams_active": true,
}

// exactMetrics bypass the buffer (RULE-8): every increment is written in the caller's transaction.
var exactMetrics = map[string]bool{"rule_evaluations": true}

const (
	shardCount = 32
	maxDimLen  = 200
)

// cellKey is comparable and allocation free: period is year*12+month-1 (UTC), so no time.Time is built on the hot path.
type cellKey struct {
	ws     uuid.UUID
	metric string
	dim    string
	period int
}

func (k cellKey) periodStart() time.Time {
	return time.Date(int(k.period/12), time.Month(k.period%12+1), 1, 0, 0, 0, 0, time.UTC)
}

func periodOf(t time.Time) int {
	y, m, _ := t.Date()
	return y*12 + int(m) - 1
}

func validDim(dim string) bool { return len(dim) <= maxDimLen && utf8.ValidString(dim) }

type shard struct {
	mu sync.Mutex
	m  map[cellKey]int64
	_  [32]byte // keep neighbouring shard locks off one cache line
}

// buffer is the sharded in-process staging area for counters. A full buffer drops a NEW key (counted); it never blocks and never grows.
type buffer struct {
	shards  [shardCount]shard
	fmu     sync.Mutex
	flying  map[cellKey]int64 // drained cells whose Apply has not finished: still part of the unflushed amount
	incs    atomic.Int64
	keys    atomic.Int64
	dropped atomic.Int64
	spilled atomic.Int64 // cells restored beyond max after a failed flush (kept, never dropped)
	max     int64
	at      int64
}

// admit reserves one new key against the cap with a CAS loop, so concurrent first writes can never exceed max.
func (b *buffer) admit() bool {
	for {
		n := b.keys.Load()
		if n >= b.max {
			return false
		}
		if b.keys.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

func newBuffer(max, at int) *buffer {
	b := &buffer{max: int64(max), at: int64(at), flying: map[cellKey]int64{}}
	for i := range b.shards {
		b.shards[i].m = map[cellKey]int64{}
	}
	return b
}

func (b *buffer) shardOf(k cellKey) *shard {
	return &b.shards[binary.LittleEndian.Uint64(k.ws[8:])%shardCount]
}

// add stages n and reports whether the increment count reached the size trigger.
func (b *buffer) add(k cellKey, n int64) (full bool) {
	s := b.shardOf(k)
	s.mu.Lock()
	old, ok := s.m[k]
	if !ok && !b.admit() {
		s.mu.Unlock()
		b.dropped.Add(1)
		return false
	}
	s.m[k] = satAdd(old, n)
	s.mu.Unlock()
	return b.incs.Add(1) >= b.at
}

func satAdd(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

// peek is the unflushed amount of one cell: pending plus drained-but-not-settled. It takes fmu first, the same order as drain, so a cell is
// never in neither place while a drain moves it.
func (b *buffer) peek(k cellKey) int64 {
	b.fmu.Lock()
	defer b.fmu.Unlock()
	s := b.shardOf(k)
	s.mu.Lock()
	v := s.m[k]
	s.mu.Unlock()
	return satAdd(v, b.flying[k])
}

type cell struct {
	k cellKey
	v int64
}

// drain empties every shard and returns the cells. fmu is held throughout and each cell is recorded in flying before its shard is
// released, so peek (fmu first) sees every increment either pending or in flight.
func (b *buffer) drain() []cell {
	var out []cell
	b.fmu.Lock()
	defer b.fmu.Unlock()
	for i := range b.shards {
		s := &b.shards[i]
		s.mu.Lock()
		m := s.m
		s.m = map[cellKey]int64{}
		for k, v := range m {
			b.flying[k] = satAdd(b.flying[k], v)
			out = append(out, cell{k, v})
		}
		s.mu.Unlock()
		b.keys.Add(-int64(len(m)))
	}
	b.incs.Store(0)
	return out
}

// settle ends a flush: the drained cells stop being visible as unflushed (they are stored, or were restored by restore first).
func (b *buffer) settle() {
	b.fmu.Lock()
	b.flying = map[cellKey]int64{}
	b.fmu.Unlock()
}

// restore merges cells of a failed flush back. They were admitted before the drain, but new keys may have taken their slots meanwhile. The
// cap is hard for new writers, so the safest choice is: a restored key that no longer fits is still kept (an increment already admitted is
// never dropped, exact or not) and counted in spilled; new keys are refused until a flush drains the overflow. The buffer is therefore bounded
// by max plus one failed batch, and nothing admitted is lost.
func (b *buffer) restore(cells []cell) {
	for _, c := range cells {
		s := b.shardOf(c.k)
		s.mu.Lock()
		old, ok := s.m[c.k]
		if !ok {
			if b.keys.Add(1) > b.max {
				b.spilled.Add(1)
			}
		}
		s.m[c.k] = satAdd(old, c.v)
		s.mu.Unlock()
	}
}
