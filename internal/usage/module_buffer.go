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

const (
	shardCount = 32
	maxDimLen  = 200
)

// cellKey is comparable and allocation free: period is year*12+month-1 (UTC), so no time.Time is built on the hot path.
type cellKey struct {
	ws     uuid.UUID
	metric string
	dim    string
	period int32
}

func (k cellKey) periodStart() time.Time {
	return time.Date(int(k.period/12), time.Month(k.period%12+1), 1, 0, 0, 0, 0, time.UTC)
}

func periodOf(t time.Time) int32 {
	y, m, _ := t.Date()
	return int32(y*12 + int(m) - 1)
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
	incs    atomic.Int64
	keys    atomic.Int64
	dropped atomic.Int64
	max     int64
	at      int64
}

func newBuffer(max, at int) *buffer {
	b := &buffer{max: int64(max), at: int64(at)}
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
	if !ok && b.keys.Load() >= b.max {
		s.mu.Unlock()
		b.dropped.Add(1)
		return false
	}
	if !ok {
		b.keys.Add(1)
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

// peek is the unflushed amount of one cell.
func (b *buffer) peek(k cellKey) int64 {
	s := b.shardOf(k)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[k]
}

type cell struct {
	k cellKey
	v int64
}

// drain empties every shard and returns the cells.
func (b *buffer) drain() []cell {
	var out []cell
	for i := range b.shards {
		s := &b.shards[i]
		s.mu.Lock()
		m := s.m
		s.m = map[cellKey]int64{}
		s.mu.Unlock()
		b.keys.Add(-int64(len(m)))
		for k, v := range m {
			out = append(out, cell{k, v})
		}
	}
	b.incs.Store(0)
	return out
}

// restore merges cells of a failed flush back; they were admitted before, so the key bound does not apply.
func (b *buffer) restore(cells []cell) {
	for _, c := range cells {
		s := b.shardOf(c.k)
		s.mu.Lock()
		old, ok := s.m[c.k]
		if !ok {
			b.keys.Add(1)
		}
		s.m[c.k] = satAdd(old, c.v)
		s.mu.Unlock()
	}
}
