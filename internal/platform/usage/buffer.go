package usage

import (
	"bytes"
	"math"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// metricKinds is the allow-list of usage_counters.metric (06 13.7 check); true = gauge. Anything else is refused at Add, so one bad
// row can never poison a multi-row upsert.
var metricKinds = map[string]bool{
	"rule_evaluations": false, "translation_chars": false, "ai_tokens_in": false, "ai_tokens_out": false, "api_requests": false,
	"api_cost": false, "webhook_deliveries": false, "emails_sent": false, "export_bytes": false, "issues_created": false,
	"storage_bytes": true, "seats_active": true, "seats_billed": true, "issues_active": true, "teams_active": true,
}

type cellKey struct {
	ws     uuid.UUID
	metric string
	period time.Time
	dim    string
}

type cell struct {
	v     int64
	gauge bool
}

// buffer is the bounded in-process staging area. A full buffer drops a NEW key (counted), it never blocks and never grows.
type buffer struct {
	mu       sync.Mutex
	pend     map[cellKey]cell
	inflight map[cellKey]cell
	max, at  int
	incs     int
	dropped  atomic.Int64
}

func newBuffer(max, at int) *buffer {
	return &buffer{pend: map[cellKey]cell{}, inflight: map[cellKey]cell{}, max: max, at: at}
}

// add stages n and reports whether the increment count reached the size trigger.
func (b *buffer) add(k cellKey, n int64, gauge bool) (full bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.put(k, cell{n, gauge}, false)
	b.incs++
	return b.incs >= b.at
}

// put stages c. A new key (neither pending nor in flight) counts pending plus in-flight cells against max; force (restoring a failed flush) bypasses the bound
// because those cells were admitted already, so only newly arriving increments are ever dropped.
func (b *buffer) put(k cellKey, c cell, force bool) {
	old, ok := b.pend[k]
	_, admitted := b.inflight[k]
	if !ok && !force && !admitted { // a key already in flight was admitted: its later increments are never dropped
		used := len(b.pend)
		for ik := range b.inflight {
			if _, p := b.pend[ik]; !p {
				used++
			}
		}
		if used >= b.max {
			b.dropped.Add(1)
			return
		}
	}
	if !c.gauge && ok && !old.gauge {
		c.v = satAdd(old.v, c.v)
	}
	b.pend[k] = c
}

func satAdd(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

// drain moves everything to inflight (still visible to read) and returns rows in primary-key order (DEC-2 lock order).
func (b *buffer) drain() []Row {
	b.mu.Lock()
	defer b.mu.Unlock()
	rows := make([]Row, 0, len(b.pend))
	for k, c := range b.pend {
		b.inflight[k] = c
		rows = append(rows, Row{Workspace: k.ws, Metric: k.metric, Period: k.period, Dimension: k.dim, Kind: kindOf(c.gauge), Value: c.v})
	}
	b.pend, b.incs = map[cellKey]cell{}, 0
	sort.Slice(rows, func(i, j int) bool { return rows[i].less(rows[j]) })
	return rows
}

func kindOf(gauge bool) string {
	if gauge {
		return "gauge"
	}
	return "counter"
}

// done ends a flush: success forgets the rows, failure merges them back (a newer gauge wins) so nothing is lost silently.
func (b *buffer) done(ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !ok {
		for k, c := range b.inflight {
			if _, has := b.pend[k]; has && c.gauge {
				continue
			}
			b.put(k, c, true)
		}
	}
	b.inflight = map[cellKey]cell{}
}

// read returns the unflushed amount (skipInflight: the in-flight cells are already stored) and whether it replaces (gauge) or adds to the stored total.
func (b *buffer) read(k cellKey, skipInflight bool) (v int64, gauge, found bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p, pok := b.pend[k]
	f, fok := b.inflight[k]
	if skipInflight { // already in the stored total
		f, fok = cell{}, false
	}
	switch {
	case pok && p.gauge:
		return p.v, true, true
	case fok && f.gauge && !pok:
		return f.v, true, true
	}
	return satAdd(p.v, f.v), false, pok || fok
}

func (r Row) less(o Row) bool {
	if c := bytes.Compare(r.Workspace[:], o.Workspace[:]); c != 0 {
		return c < 0
	}
	if r.Metric != o.Metric {
		return r.Metric < o.Metric
	}
	if !r.Period.Equal(o.Period) {
		return r.Period.Before(o.Period)
	}
	return r.Dimension < o.Dimension
}
