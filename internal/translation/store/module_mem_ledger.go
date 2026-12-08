package store

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
	"github.com/manish96170/draqen-api/internal/translation"
)

// UsageRow mirrors a translation_usage row.
type UsageRow struct {
	Chars, CacheHitChars          int64
	Requests, CacheHits, Failures int
	CostMicros                    *int64
}

type memRow struct {
	ws       uuid.UUID
	month    time.Time
	provider string
	UsageRow
}

// MemLedger is an in-memory translation.Ledger with the semantics of PgLedger.
type MemLedger struct {
	mu   sync.Mutex
	rows map[string]*memRow
	seen *dedupe
}

var _ translation.Ledger = (*MemLedger)(nil)

func NewMemLedger() *MemLedger {
	return &MemLedger{rows: map[string]*memRow{}, seen: newDedupe(dedupeWindow)}
}

func memRowKey(ws uuid.UUID, month time.Time, provider string) string {
	return tenantcache.Key(ws, "trusage", month.UTC().Format("2006-01"), provider)
}

func (m *MemLedger) row(ws uuid.UUID, month time.Time, provider string) *memRow {
	id := memRowKey(ws, month, provider)
	r := m.rows[id]
	if r == nil {
		r = &memRow{ws: ws, month: month, provider: provider}
		m.rows[id] = r
	}
	return r
}

// Usage returns the row of (ws, month, provider); the zero row when none exists.
func (m *MemLedger) Usage(ws uuid.UUID, month time.Time, provider string) UsageRow {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.rows[memRowKey(ws, translation.MonthStart(month), provider)]; r != nil {
		return r.UsageRow
	}
	return UsageRow{}
}

func (m *MemLedger) planUsed(ws uuid.UUID, month time.Time, excl []string) int64 {
	var sum int64
	for _, r := range m.rows {
		if r.ws == ws && r.month.Equal(month) && !slices.Contains(excl, r.provider) {
			sum += r.Chars
		}
	}
	return sum
}

func (m *MemLedger) Reserve(_ context.Context, q translation.ReserveRequest) (translation.Reservation, error) {
	month := translation.MonthStart(q.Month)
	res := translation.Reservation{WS: q.WS, Month: month, Provider: q.Provider, Chars: q.Chars}
	if q.Chars <= 0 || q.Provider == "" {
		return res, errors.New("translation store: reserve needs a provider and a positive amount")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if q.PlanCap != nil && m.planUsed(q.WS, month, q.PlanExclude)+q.Chars > *q.PlanCap {
		return res, translation.ErrPlanCap
	}
	r := m.row(q.WS, month, q.Provider)
	if q.ProviderCap != nil && r.Chars+q.Chars > *q.ProviderCap {
		return res, translation.ErrProviderCap
	}
	r.Chars += q.Chars
	return res, nil
}

func (m *MemLedger) Commit(_ context.Context, res translation.Reservation, o translation.Outcome) (bool, error) {
	if o.RequestID == "" || res.Provider == "" {
		return false, errors.New("translation store: commit needs a request id and a provider")
	}
	if !m.seen.claim(res.WS, o.DedupeKey(res)) {
		return false, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.row(res.WS, translation.MonthStart(res.Month), res.Provider)
	if !o.HitsOnly {
		r.Chars = max(r.Chars+o.Billed-res.Chars, 0)
	}
	r.Requests += o.Requests
	r.CacheHits += o.CacheHits
	r.CacheHitChars += o.CacheHitChars
	r.Failures += o.Failures
	if o.CostMicros != nil {
		c := *o.CostMicros
		if r.CostMicros != nil {
			c += *r.CostMicros
		}
		r.CostMicros = &c
	}
	return true, nil
}
