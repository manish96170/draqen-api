package customers

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

type fakeCust struct {
	ID      uuid.UUID
	ARR     *int64
	Cur     string
	Base    *int64
	Ver     *string
	Deleted bool
	Version int
	Touched int // times the rebase wrote the row
}

// fakeFX is an in-memory FXStore + FXSettings + FXNotifier + enqueue recorder over one workspace.
type fakeFX struct {
	mu             sync.Mutex
	Stored         FXStored
	Custs          []*fakeCust
	Health         bool
	Notices        []string // dedupe keys that produced a notice
	noticeAt       map[string]time.Time
	Now            time.Time
	Enqueued       []string
	Batches        []int
	Shared         []db.Querier // queriers that took the shared FX lock
	EmptyAt        []db.Querier // queriers whose RebaseBatch came back empty
	EnqAt          []db.Querier
	BatchAt        []db.Querier
	afterApply     func()
	Locked         map[uuid.UUID]bool // rows another transaction holds: SKIP LOCKED passes them
	LoadErr        error
	CustomerChecks int
	EnqPayload     []string
	EnqGroup       []string
	FailAfter      int // fail RebaseApply on this batch (1-based); 0 never
	applies        int
}

func newFakeFX(base string) *fakeFX {
	return &fakeFX{Stored: FXStored{Table: Table{Base: base, Rates: map[string]Rate{}}}, noticeAt: map[string]time.Time{}, Now: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)}
}

func (f *fakeFX) LoadFX(context.Context, db.Querier, uuid.UUID, bool) (FXStored, error) {
	if f.LoadErr != nil {
		return FXStored{}, f.LoadErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Stored, nil
}

func (f *fakeFX) SaveFX(_ context.Context, _ db.Tx, _ uuid.UUID, t Table) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Stored = FXStored{Found: true, Table: t, Version: f.Stored.Version + 1}
	return f.Stored.Version, nil
}

func (f *fakeFX) MissingRates(_ context.Context, _ db.Tx, _ uuid.UUID, _ []string, key string, window time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if at, ok := f.noticeAt[key]; ok && f.Now.Sub(at) < window {
		return nil
	}
	f.noticeAt[key] = f.Now
	f.Notices = append(f.Notices, key)
	return nil
}

func (f *fakeFX) enqueue(_ context.Context, tx db.Tx, kind string, payload any, o jobs.JobOpts) (uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Enqueued = append(f.Enqueued, kind+"|"+o.DedupeKey)
	f.EnqAt = append(f.EnqAt, tx)
	raw, _ := json.Marshal(payload)
	f.EnqPayload, f.EnqGroup = append(f.EnqPayload, string(raw)), append(f.EnqGroup, o.GroupKey)
	return uuid.New(), nil
}

func (f *fakeFX) LockFX(context.Context, db.Querier, uuid.UUID) error { return nil }

func (f *fakeFX) LockFXShared(_ context.Context, q db.Querier, _ uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Shared = append(f.Shared, q)
	return nil
}

func (f *fakeFX) FXMissing(_ context.Context, _ db.Querier, _ uuid.UUID, base string, have []string, limit int) ([]string, error) {
	m := f.missing(base, have)
	if len(m) > limit {
		m = m[:limit]
	}
	return m, nil
}

func (f *fakeFX) FXMissingCount(_ context.Context, _ db.Querier, _ uuid.UUID, base string, have []string) (int, error) {
	n := 0
	for _, c := range f.live() {
		if c.Cur != base && !slices.Contains(have, c.Cur) {
			n++
		}
	}
	return n, nil
}
