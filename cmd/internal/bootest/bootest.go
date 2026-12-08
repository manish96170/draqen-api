// Package bootest holds the fakes of the ports the binaries cannot yet build for real (F00-U24 tests). It is never linked into a binary.
package bootest

import (
	"context"
	"net/url"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// DSN is a syntactically valid DSN that nothing listens on: db.Open dials nothing.
var DSN = (&url.URL{Scheme: "postgres", User: url.UserPassword("u", "pw"), Host: "127.0.0.1:1", Path: "/d"}).String()

type Snaps struct{ authz.SnapshotLoader }

func (Snaps) Epochs(context.Context, db.Querier, uuid.UUID, uuid.UUID) (reqctx.Epochs, error) {
	return reqctx.Epochs{}, nil
}

type FlagSrc struct{}

func (FlagSrc) Load(context.Context, uuid.UUID) ([]flags.Flag, error) { return nil, nil }

type Store struct{ ratelimit.Store }

type SQS struct{}

func (SQS) SendBatch(context.Context, string, []queue.BatchEntry) (queue.BatchResult, error) {
	return queue.BatchResult{}, nil
}

// CountingSSM is an SSM fake that counts GetParameters calls.
type CountingSSM struct {
	mu    sync.Mutex
	Calls int
	Vals  map[string]string
}

func (c *CountingSSM) GetParameters(_ context.Context, names []string) (map[string]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Calls++
	out := map[string]string{}
	for _, n := range names {
		out[n] = c.Vals[n]
	}
	return out, nil
}

// Env is a Lookup over key/value pairs.
func Env(kv ...string) bootstrap.Lookup {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

// Ports are fakes of every port the repository cannot yet supply.
func Ports() bootstrap.Options {
	return bootstrap.Options{Snapshots: Snaps{}, FlagsSource: FlagSrc{}, LimiterStore: Store{}, SQS: SQS{},
		Catalogue: func(string) (events.CatEvent, bool) { return events.CatEvent{}, false }}
}
