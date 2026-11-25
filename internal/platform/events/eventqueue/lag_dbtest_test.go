//go:build dbtest

package eventqueue_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

func alertCtx() context.Context {
	cat := func(t string) (events.CatEvent, bool) {
		return events.CatEvent{Type: t, Visibility: "internal", Idempotency: "n/a", Ordering: "N", Topics: []string{"events-config"}}, t == events.LagAlertType
	}
	return events.WithDeps(context.Background(), events.Deps{Catalogue: cat})
}

// The oldest unrelayed row decides the lag: 11 minutes raises system.outbox_lag_alert once per window (an instance row routed to events-config),
// 9 minutes raises nothing; the metrics and outbox_relay_state carry the numbers.
func TestLagMetricAndAlertEvent(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 4, "events-rules")
	m := &metrics{}
	r := newRelay(t, e, &recPub{}, m)
	age := func(min int) {
		if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET created_at = now() - make_interval(mins => $1) WHERE sync_id = 1", min); err != nil {
			t.Fatal(err)
		}
	}
	age(9)
	lag, err := r.Health(alertCtx(), 0)
	if err != nil || lag.Unrelayed != 4 || lag.Oldest.Minutes() < 8.9 || lag.Oldest.Minutes() > 9.5 {
		t.Fatalf("lag %+v, err %v", lag, err)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE type = $1", events.LagAlertType) != 0 {
		t.Fatal("an alert below the threshold")
	}
	age(11)
	for i := 0; i < 2; i++ {
		if lag, err = r.Health(alertCtx(), 0); err != nil || lag.Oldest.Minutes() < 10.9 {
			t.Fatalf("lag %+v, err %v", lag, err)
		}
	}
	if n := scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE type = $1 AND workspace_id IS NULL AND topics = '{events-config}'", events.LagAlertType); n != 1 {
		t.Fatalf("%d alert events in one window, want 1", n)
	}
	var raw []byte
	if err := e.admin.QueryRow(context.Background(), "SELECT envelope FROM outbox WHERE type = $1", events.LagAlertType).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var w struct {
		Payload map[string]any `json:"payload"`
	}
	if json.Unmarshal(raw, &w) != nil || w.Payload["lag_s"].(float64) < 660 || w.Payload["unrelayed"].(float64) < 4 || w.Payload["oldest_id"] == nil {
		t.Fatalf("payload %v", w.Payload)
	}
	if m.get("outbox_lag_seconds") < 660 || m.get("outbox_unrelayed") < 4 {
		t.Fatalf("metrics: lag %.0f unrelayed %.0f", m.get("outbox_lag_seconds"), m.get("outbox_unrelayed"))
	}
	if scalar[int](t, e.admin, "SELECT lag_seconds FROM outbox_relay_state WHERE relay_name = 'outbox'") < 660 {
		t.Fatal("lag_seconds not recorded")
	}
}

// An alert that cannot be raised (no catalogue entry) is an error of Health, not silence; the lag metric is then not claimed either.
func TestAlertWithoutCatalogueIsLoud(t *testing.T) {
	e := startPG(t)
	seed(t, e.admin, uuid.New(), 1, 1, "events-rules")
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET created_at = now() - interval '30 minutes'"); err != nil {
		t.Fatal(err)
	}
	if _, err := newRelay(t, e, &recPub{}, nil).Health(context.Background(), 0); !errors.Is(err, events.ErrNoCatalogue) {
		t.Fatalf("got %v", err)
	}
}
