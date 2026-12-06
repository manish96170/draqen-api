//go:build dbtest

package eventqueue_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

func ackDispatcher(t *testing.T, e env, on func(context.Context, events.CatchUpSignal), m *metrics, cs ...events.Consumer) *events.Dispatcher {
	t.Helper()
	return ackDispatcherAt(t, e, nil, on, m, cs...)
}

func ackDispatcherAt(t *testing.T, e env, clk clock.Clock, on func(context.Context, events.CatchUpSignal), m *metrics, cs ...events.Consumer) *events.Dispatcher {
	t.Helper()
	cfg := events.DispatcherConfig{DB: e.open(t), Registry: sealed(t, cs...), OnCatchUp: on, Clock: clk}
	if m != nil {
		cfg.Metrics = m
	}
	d, err := events.NewDispatcher(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

type fenceDoc struct {
	Epoch  int64 `json:"epoch"`
	Queues map[string]struct {
		SyncID  int64     `json:"sync_id"`
		EventID uuid.UUID `json:"event_id"`
	} `json:"queues"`
}

func (e env) fenceDoc(t *testing.T, ws uuid.UUID) (d fenceDoc, leader *string) {
	t.Helper()
	l, ref := e.fence(t, ws)
	if err := json.Unmarshal([]byte(ref), &d); err != nil {
		t.Fatal(err)
	}
	return d, l
}
