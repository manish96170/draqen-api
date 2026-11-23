package testkit

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/usage"
)

var (
	_ entitlements.Source   = (*EntSource)(nil)
	_ entitlements.Epochs   = (*EntEpochs)(nil)
	_ entitlements.Renderer = RequiredPlain{}
	_ flags.Source          = (*FlagSource)(nil)
	_ usage.Sink            = (*UsageSink)(nil)
	_ usage.Ticker          = (*ManualTicker)(nil)
	_ usage.Notifier        = (*UsageNotes)(nil)
)

// EntSource serves one fixed Snapshot for every workspace.
type EntSource struct{ Snap entitlements.Snapshot }

func (s *EntSource) Load(context.Context, uuid.UUID) (entitlements.Snapshot, error) {
	return s.Snap, nil
}

// EntEpochs is a settable config epoch.
type EntEpochs struct {
	mu sync.Mutex
	N  int64
}

func (e *EntEpochs) Epoch(context.Context, uuid.UUID) (int64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.N, nil
}

// RequiredPlain returns the RequiredError itself.
type RequiredPlain struct{}

func (RequiredPlain) Required(r *entitlements.RequiredError) error { return r }

// FlagSource serves fixed rows.
type FlagSource struct{ Rows []flags.Flag }

func (s *FlagSource) Load(context.Context, uuid.UUID) ([]flags.Flag, error) { return s.Rows, nil }

// UsageSink records upserted rows and reads back zero.
type UsageSink struct {
	mu   sync.Mutex
	Rows []usage.Row
}

func (s *UsageSink) Upsert(_ context.Context, r []usage.Row) error {
	s.mu.Lock()
	s.Rows = append(s.Rows, r...)
	s.mu.Unlock()
	return nil
}

func (s *UsageSink) Total(context.Context, uuid.UUID, time.Time, string, string) (int64, error) {
	return 0, nil
}

// ManualTicker fires only when a test sends on Ch.
type ManualTicker struct{ Ch chan time.Time }

func (t *ManualTicker) C() <-chan time.Time { return t.Ch }
func (t *ManualTicker) Stop()               {}

// UsageNotes records crossings.
type UsageNotes struct {
	mu  sync.Mutex
	Got []usage.Crossing
}

func (n *UsageNotes) Crossed(_ context.Context, c usage.Crossing) error {
	n.mu.Lock()
	n.Got = append(n.Got, c)
	n.mu.Unlock()
	return nil
}
