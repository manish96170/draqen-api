package cycles_test

import (
	"context"
	"sort"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// memCap is an in-memory CapacityStore with the semantics the service relies on: rows are unique per (cycle, user), an upsert replaces the row and clears
// auto_copied, InsertCopied leaves an existing row alone.
type memCap struct {
	mu       sync.Mutex
	rows     map[uuid.UUID]map[uuid.UUID]cycles.CapacityRow
	setBy    map[uuid.UUID]map[uuid.UUID]*uuid.UUID
	eligible map[uuid.UUID]bool
	all      bool
	load     map[uuid.UUID]map[uuid.UUID][2]float64
	unassign map[uuid.UUID]float64
	days     []int
	prev     map[uuid.UUID]uuid.UUID
	source   map[uuid.UUID][]cycles.CapacityRow
	totals   map[uuid.UUID]float64
	upserts  int
	failNext bool
}

func newMemCap() *memCap {
	return &memCap{rows: map[uuid.UUID]map[uuid.UUID]cycles.CapacityRow{}, setBy: map[uuid.UUID]map[uuid.UUID]*uuid.UUID{}, eligible: map[uuid.UUID]bool{},
		load: map[uuid.UUID]map[uuid.UUID][2]float64{}, unassign: map[uuid.UUID]float64{}, days: []int{1, 2, 3, 4, 5}, prev: map[uuid.UUID]uuid.UUID{},
		source: map[uuid.UUID][]cycles.CapacityRow{}, totals: map[uuid.UUID]float64{}}
}

func (m *memCap) Eligible(_ context.Context, _ db.Querier, _, _ uuid.UUID, users []uuid.UUID) (map[uuid.UUID]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[uuid.UUID]bool{}
	for _, u := range users {
		if m.all || m.eligible[u] {
			out[u] = true
		}
	}
	return out, nil
}

func (m *memCap) Count(_ context.Context, _ db.Querier, _, cycle uuid.UUID) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.rows[cycle]), nil
}

func (m *memCap) Current(_ context.Context, _ db.Querier, _, cycle uuid.UUID, users []uuid.UUID) (map[uuid.UUID]cycles.CapacityRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[uuid.UUID]cycles.CapacityRow{}
	for _, u := range users {
		if r, ok := m.rows[cycle][u]; ok {
			out[u] = r
		}
	}
	return out, nil
}

func (m *memCap) Upsert(_ context.Context, _ db.Querier, _, cycle uuid.UUID, _ cycles.CapacityUnit, by *uuid.UUID, rows []cycles.CapacityRow) (map[uuid.UUID]uuid.UUID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.upserts++
	if m.rows[cycle] == nil {
		m.rows[cycle] = map[uuid.UUID]cycles.CapacityRow{}
	}
	if m.setBy[cycle] == nil {
		m.setBy[cycle] = map[uuid.UUID]*uuid.UUID{}
	}
	ids := map[uuid.UUID]uuid.UUID{}
	for _, r := range rows {
		if o, ok := m.rows[cycle][r.UserID]; ok {
			r.ID = o.ID
		}
		r.AutoCopied = false
		m.rows[cycle][r.UserID], m.setBy[cycle][r.UserID] = r, by
		ids[r.UserID] = r.ID
	}
	return ids, nil
}

func (m *memCap) RefreshTotal(_ context.Context, _ db.Querier, _, cycle uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := 0.0
	for _, r := range m.rows[cycle] {
		t += r.Capacity
	}
	m.totals[cycle] = t
	return nil
}

func (m *memCap) Report(_ context.Context, _ db.Querier, _ visibility.Composer, _ reqctx.Actor, c cycles.Cycle) (cycles.CapacityReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var rep cycles.CapacityReport
	for _, r := range m.rows[c.ID] {
		l := m.load[c.ID][r.UserID]
		rep.Members = append(rep.Members, cycles.MemberLoad{CapacityRow: r, Planned: l[0], Completed: l[1]})
		rep.CapacityTotal += r.Capacity
	}
	sort.Slice(rep.Members, func(i, j int) bool { return rep.Members[i].UserID.String() < rep.Members[j].UserID.String() })
	for _, l := range m.load[c.ID] {
		rep.PlannedTotal += l[0]
	}
	rep.UnassignedPlanned = m.unassign[c.ID]
	rep.PlannedTotal += rep.UnassignedPlanned
	return rep, nil
}

func (m *memCap) WorkingDays(context.Context, db.Querier, uuid.UUID) ([]int, error) {
	return m.days, nil
}

func (m *memCap) Previous(_ context.Context, _ db.Querier, _, team uuid.UUID, _ int) (uuid.UUID, bool, error) {
	p, ok := m.prev[team]
	return p, ok, nil
}

func (m *memCap) Source(_ context.Context, _ db.Querier, _, from, _ uuid.UUID, limit int) ([]cycles.CapacityRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.source[from]
	if len(s) > limit {
		s = s[:limit]
	}
	return append([]cycles.CapacityRow(nil), s...), nil
}

func (m *memCap) InsertCopied(_ context.Context, _ db.Querier, _, to uuid.UUID, _ cycles.CapacityUnit, rows []cycles.CapacityRow) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rows[to] == nil {
		m.rows[to] = map[uuid.UUID]cycles.CapacityRow{}
	}
	n := 0
	for _, r := range rows {
		if _, ok := m.rows[to][r.UserID]; ok {
			continue
		}
		r.AutoCopied, r.TimeOffDays, r.Note = true, 0, nil
		m.rows[to][r.UserID] = r
		n++
	}
	return n, nil
}

// capSetting answers the setting per team; a team that is not listed is enabled unless off is set.
type capSetting struct {
	off bool
	err error
}

func (s capSetting) Enabled(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) {
	return !s.off, s.err
}

// ownGate decides cycle.capacity.edit like the engine does for a holder under own_only: every row of the request must be the caller's own (the attributes
// the service sends name the foreign member otherwise). Other atoms go to the embedded fake.
type ownGate struct {
	*testkit.Authorizer
	ownOnly bool
	asked   []string
	scopes  []authz.Scope
}

func (g *ownGate) Require(ctx context.Context, a reqctx.Actor, atom string, sc authz.Scope, hide bool) error {
	g.asked = append(g.asked, atom)
	g.scopes = append(g.scopes, sc)
	if atom == "cycle.capacity.edit" && g.ownOnly && sc.Attrs.CreatorID != a.UserID {
		return apperr.New(apperr.CodeForbidden, "")
	}
	return g.Authorizer.Require(ctx, a, atom, sc, hide)
}
