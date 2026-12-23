package billing_test

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/billing"
)

var ws = uuid.MustParse("00000000-0000-7000-8000-000000000001")

type fakes struct {
	mu       sync.Mutex
	counts   billing.SeatCounts
	set      billing.SeatSettings
	rows     []billing.LedgerRow
	snaps    map[time.Time]billing.Snapshot
	emitted  []billing.SeatEventOut
	enqueued []string
	gauges   map[string]int64
	runs     map[string]bool
	sub      billing.SeatSubscription
	q0       int
	basis    string
	credit   bool
	hosted   bool
	invItems []billing.InvoiceItemInput
	qtySets  []billing.SeatUpdate
	failItem int
	billing.Provider
}

func newFakes() *fakes {
	return &fakes{set: billing.SeatSettings{PlanKey: "plus", Policy: billing.PolicyAllActiveHumans}, snaps: map[time.Time]billing.Snapshot{},
		gauges: map[string]int64{}, runs: map[string]bool{}, basis: billing.BasisEOD, hosted: true,
		sub: billing.SeatSubscription{Ref: "sub_1", CustomerRef: "cus_1", Interval: "month", Currency: "usd", Quantity: 5, UnitPriceCents: 1000,
			PeriodStart: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}, q0: 5}
}

func (f *fakes) CountSeats(context.Context, uuid.UUID) (billing.SeatCounts, error) {
	return f.counts, nil
}
func (f *fakes) Settings(context.Context, uuid.UUID) (billing.SeatSettings, error) { return f.set, nil }
func (f *fakes) SetSettings(_ context.Context, _ uuid.UUID, s billing.SeatSettings) error {
	f.set = s
	return nil
}
func (f *fakes) AppendAtHead(_ context.Context, _ uuid.UUID, key string, build func(billing.LedgerHead) (billing.LedgerRow, error)) (billing.AppendResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, x := range f.rows {
		if x.Key == key {
			return billing.AppendResult{Row: x, Existing: true}, nil
		}
	}
	var head billing.LedgerHead
	if n := len(f.rows); n > 0 {
		head = billing.LedgerHead{ID: f.rows[n-1].ID, After: f.rows[n-1].After}
	}
	row, err := build(head)
	if err != nil {
		return billing.AppendResult{}, err
	}
	f.rows = append(f.rows, row)
	return billing.AppendResult{Row: row, Before: head}, nil
}
func (f *fakes) LedgerByKey(_ context.Context, _ uuid.UUID, k string) (billing.LedgerRow, bool, error) {
	for _, x := range f.rows {
		if x.Key == k {
			return x, true, nil
		}
	}
	return billing.LedgerRow{}, false, nil
}
func (f *fakes) Head(context.Context, uuid.UUID) (billing.LedgerHead, error) {
	if len(f.rows) == 0 {
		return billing.LedgerHead{}, nil
	}
	l := f.rows[len(f.rows)-1]
	return billing.LedgerHead{ID: l.ID, After: l.After}, nil
}
func (f *fakes) PeakBetween(_ context.Context, _ uuid.UUID, from, to time.Time) (billing.Seats, error) {
	var p billing.Seats
	for _, r := range f.rows {
		if r.Kind[:5] == "seat_" && !r.OccurredAt.Before(from) && r.OccurredAt.Before(to) {
			p = max(p, r.After)
		}
	}
	return p, nil
}
func (f *fakes) PutSnapshot(_ context.Context, s billing.Snapshot) error {
	if old, ok := f.snaps[s.Day]; ok && !s.PolicyChanged {
		s.Peak = max(s.Peak, old.Peak)
	}
	f.snaps[s.Day] = s
	return nil
}
func (f *fakes) Snapshots(_ context.Context, _ uuid.UUID, from, to time.Time) ([]billing.SnapDay, error) {
	var out []billing.SnapDay
	for d, s := range f.snaps {
		if !d.Before(from) && !d.After(to) {
			out = append(out, billing.SnapDay{Day: d, EOD: s.Billable, Peak: s.Peak})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day.Before(out[j].Day) })
	return out, nil
}
func (f *fakes) SettleTrueup(_ context.Context, _ uuid.UUID, k, st, _ string) error {
	for i := range f.rows {
		if f.rows[i].Key == k {
			f.rows[i].Status = st
		}
	}
	return nil
}
