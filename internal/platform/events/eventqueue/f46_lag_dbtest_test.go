//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// M05: the measured lag is published and recorded even when the alert cannot be raised (no catalogue).
func TestF46LagMetricsSurviveMissingAlertCatalogue(t *testing.T) {
	e := startPG(t)
	seed(t, e.admin, uuid.New(), 1, 2, "events-rules")
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET created_at = now() - interval '30 minutes'"); err != nil {
		t.Fatal(err)
	}
	m := &metrics{}
	lag, err := newRelay(t, e, &recPub{}, m).Health(context.Background(), 0)
	if !errors.Is(err, events.ErrNoCatalogue) || lag.Unrelayed != 2 {
		t.Fatalf("lag %+v err %v", lag, err)
	}
	if m.get("outbox_lag_seconds") < 1700 || m.get("outbox_unrelayed") != 2 || m.get("outbox_lag_alert_errors_total") != 1 {
		t.Fatalf("metrics %+v", m.v)
	}
	if scalar[int](t, e.admin, "SELECT lag_seconds FROM outbox_relay_state WHERE relay_name = 'outbox'") < 1700 {
		t.Fatal("lag_seconds not recorded")
	}
}
