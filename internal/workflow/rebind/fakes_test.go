package rebind_test

import (
	"context"
	"sort"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

func id(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(tag)) }

var (
	ws, team, typ    = id("ws"), id("team"), id("type")
	oldWF, newWF     = id("old"), id("new")
	oldA, oldB, oldC = id("oldA"), id("oldB"), id("oldC")
	newA, newB       = id("newA"), id("newB")
)

func st(i uuid.UUID, cat, name string, def bool) *engine.Status {
	return &engine.Status{ID: i, Category: cat, Name: name, IsDefault: def}
}

// world is the in-memory state the fakes share: issues by status, the binding and what was emitted.
type world struct {
	mu       sync.Mutex
	issues   map[uuid.UUID]uuid.UUID
	live     map[uuid.UUID]bool
	bound    uuid.UUID
	version  int
	moves    int
	bumps    int
	emitted  []events.Event
	failMove error
	short    bool
}

func newWorld(n int, from uuid.UUID) *world {
	w := &world{issues: map[uuid.UUID]uuid.UUID{}, live: map[uuid.UUID]bool{newA: true, newB: true}, bound: oldWF, version: 1}
	for i := 0; i < n; i++ {
		w.issues[id("issue"+string(rune(i+1000)))] = from
	}
	return w
}

func (w *world) NextBatch(_ context.Context, _ db.Querier, _, _, _, _ uuid.UUID, limit int) ([]rebind.Issue, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []rebind.Issue
	for i, s := range w.issues {
		if !w.live[s] {
			out = append(out, rebind.Issue{ID: i, StatusID: s})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID.String() < out[j].ID.String() })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (w *world) Used(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID) ([]rebind.Used, error) {
	return nil, nil
}

func (w *world) Switch(_ context.Context, _ db.Querier, _, _, _, from, to uuid.UUID) (rebind.Binding, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch w.bound {
	case to:
		return rebind.Binding{WorkflowID: to, Version: w.version}, false, nil
	case from:
		w.bound, w.version = to, w.version+1
		return rebind.Binding{WorkflowID: to, Version: w.version}, true, nil
	}
	return rebind.Binding{}, false, rebind.ErrBindingChanged
}

func (w *world) MoveStatus(_ context.Context, _ db.Tx, ids []uuid.UUID, to uuid.UUID, via string) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failMove != nil {
		return 0, w.failMove
	}
	if via != rebind.Via {
		return 0, context.Canceled
	}
	for _, i := range ids {
		w.issues[i] = to
	}
	w.moves += len(ids)
	if w.short {
		return len(ids) - 1, nil
	}
	return len(ids), nil
}

func (w *world) Emit(_ context.Context, _ db.Tx, ev events.Event) error {
	w.mu.Lock()
	w.emitted = append(w.emitted, ev)
	w.mu.Unlock()
	return nil
}

func (w *world) Bump(context.Context, db.Tx, uuid.UUID) error {
	w.mu.Lock()
	w.bumps++
	w.mu.Unlock()
	return nil
}

type fakeStatuses struct {
	byWF map[uuid.UUID][]*engine.Status
}

func (f fakeStatuses) Statuses(_ context.Context, _ db.Querier, _, wf uuid.UUID) ([]*engine.Status, error) {
	return f.byWF[wf], nil
}
