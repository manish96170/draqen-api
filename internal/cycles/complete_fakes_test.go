package cycles_test

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// fakeIssue is an issue of the in-memory world of the completion tests.
type fakeIssue struct {
	ID, WS, Team uuid.UUID
	Cycle        *uuid.UUID
	Category     string
	N            int
}

// world holds the issues; memComps and fakeMover both read and write it, as the issues table would be shared.
type world struct {
	mu     sync.Mutex
	issues map[uuid.UUID]*fakeIssue
	seq    int
}

func newWorld() *world { return &world{issues: map[uuid.UUID]*fakeIssue{}} }

func (w *world) add(ws, team uuid.UUID, cycle *uuid.UUID, category string) uuid.UUID {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.seq++
	id := uuid.New()
	w.issues[id] = &fakeIssue{ID: id, WS: ws, Team: team, Cycle: cycle, Category: category, N: w.seq}
	return id
}

func (w *world) cycleOf(id uuid.UUID) *uuid.UUID {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.issues[id].Cycle
}

type memComps struct {
	w         *world
	mem       *memStore
	inserted  []cycles.NewCompletion
	items     [][]cycles.CompletionItem
	running   bool
	target    *cycles.TargetCycle
	lastFirst int
	maxRead   int
	calls     int
}

func (m *memComps) sorted(ws, cycle uuid.UUID, unfinishedOnly bool) []*fakeIssue {
	m.w.mu.Lock()
	defer m.w.mu.Unlock()
	var out []*fakeIssue
	for _, i := range m.w.issues {
		fin := i.Category == "completed" || i.Category == "canceled"
		if i.WS == ws && i.Cycle != nil && *i.Cycle == cycle && (!unfinishedOnly || !fin) {
			out = append(out, i)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].N < out[b].N })
	return out
}

func (m *memComps) Unfinished(_ context.Context, _ db.Querier, ws uuid.UUID, c cycles.Cycle, limit int) ([]cycles.UnfinishedIssue, error) {
	var out []cycles.UnfinishedIssue
	for _, i := range m.sorted(ws, c.ID, true) {
		if len(out) == limit {
			break
		}
		out = append(out, cycles.UnfinishedIssue{ID: i.ID, StatusID: uuid.Nil})
	}
	m.maxRead = max(m.maxRead, len(out))
	return out, nil
}

func (m *memComps) UnfinishedOf(_ context.Context, _ db.Querier, ws uuid.UUID, c uuid.UUID, ids []uuid.UUID) ([]cycles.UnfinishedIssue, error) {
	want := map[uuid.UUID]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []cycles.UnfinishedIssue
	for _, i := range m.sorted(ws, c, true) {
		if want[i.ID] {
			out = append(out, cycles.UnfinishedIssue{ID: i.ID})
		}
	}
	return out, nil
}

func (m *memComps) PreviewPage(_ context.Context, _ db.Querier, _ visibility.Composer, _ reqctx.Actor, c cycles.Cycle, first int, after string) (cycles.PreviewPage, error) {
	m.lastFirst = first
	all := m.sorted(c.WorkspaceID, c.ID, true)
	start := 0
	if after != "" {
		for k, i := range all {
			if i.ID.String() == after {
				start = k + 1
			}
		}
	}
	var p cycles.PreviewPage
	p.Total = len(all)
	for _, i := range all[start:] {
		if len(p.Issues) == first {
			p.HasNext = true
			break
		}
		p.Issues = append(p.Issues, cycles.PreviewIssue{ID: i.ID})
		p.EndCursor = i.ID.String()
	}
	return p, nil
}

func (m *memComps) NextTarget(_ context.Context, _ db.Querier, _ uuid.UUID, _ cycles.Cycle) (*cycles.TargetCycle, error) {
	return m.target, nil
}

func (m *memComps) InProgress(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) {
	m.calls++
	return m.running, nil
}

func (m *memComps) Insert(_ context.Context, _ db.Querier, c cycles.NewCompletion, _ uuid.UUID, items []cycles.CompletionItem) error {
	m.inserted, m.items = append(m.inserted, c), append(m.items, items)
	return nil
}

func (m *memComps) MarkCompleted(ctx context.Context, _ db.Querier, ws, id uuid.UUID, expected int, at time.Time) error {
	m.mem.mu.Lock()
	defer m.mem.mu.Unlock()
	c := m.mem.rows[id]
	if c.CompletedAt != nil || c.Version != expected {
		return cycles.ErrCompleted
	}
	c.CompletedAt, c.Version = &at, c.Version+1
	m.mem.rows[id] = c
	return nil
}
