package bootstrap

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

type fakeSSM struct {
	mu     sync.Mutex
	vals   map[string]string
	calls  [][]string
	failed error
}

func (f *fakeSSM) GetParameters(_ context.Context, names []string) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, append([]string(nil), names...))
	if f.failed != nil {
		return nil, f.failed
	}
	out := map[string]string{}
	for _, n := range names {
		if v, ok := f.vals[n]; ok {
			out[n] = v
		}
	}
	return out, nil
}

type fakeSnaps struct{}

func (fakeSnaps) Workspace(context.Context, db.Querier, uuid.UUID) (*authz.WorkspaceSnapshot, error) {
	return nil, nil
}
func (fakeSnaps) Actor(context.Context, db.Querier, uuid.UUID, uuid.UUID) (*authz.ActorSnapshot, error) {
	return nil, nil
}
func (fakeSnaps) Epochs(context.Context, db.Querier, uuid.UUID, uuid.UUID) (reqctx.Epochs, error) {
	return reqctx.Epochs{}, nil
}

type fakeCatalog struct{}

func (fakeCatalog) Has(string) bool { return true }

type fakeFlags struct{}

func (fakeFlags) Load(context.Context, uuid.UUID) ([]flags.Flag, error) { return nil, nil }

type fakeStore struct{}

func (fakeStore) Merge(context.Context, []ratelimit.Delta) ([]ratelimit.Merged, error) {
	return nil, nil
}
func (fakeStore) AddUsage(context.Context, []ratelimit.UsageRow) error { return nil }

type fakeSQS struct{}

func (fakeSQS) SendBatch(context.Context, string, []queue.BatchEntry) (queue.BatchResult, error) {
	return queue.BatchResult{}, nil
}

func catalogue(string) (events.CatEvent, bool) { return events.CatEvent{}, false }

func env(kv ...string) Lookup {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func fullOptions(l Lookup) Options {
	return Options{Lookup: l, Snapshots: fakeSnaps{}, AuthzCatalog: fakeCatalog{}, FlagsSource: fakeFlags{}, Catalogue: catalogue,
		LimiterStore: fakeStore{}, SQS: fakeSQS{}}
}
