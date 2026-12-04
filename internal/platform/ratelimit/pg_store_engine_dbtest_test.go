//go:build dbtest

package ratelimit_test

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

type noMetrics struct{}

func (noMetrics) Count(context.Context, string, float64, ...obs.Dim)        {}
func (noMetrics) Timing(context.Context, string, time.Duration, ...obs.Dim) {}

// Two engines of two "instances" share one persisted bucket through the Postgres store on the real roles: the cold second instance reads the
// level the first one flushed (the lease), refreshes from the merge and stops at the shared capacity; usage rows land in api_usage_hourly.
func TestEnginesShareTheBucketThroughPgStore(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	mk := func() *ratelimit.Engine {
		en, err := ratelimit.New(ratelimit.Config{Store: s, Metrics: noMetrics{}, FlushAfter: 1 << 30, StoreTimeout: 10 * time.Second,
			Defaults: map[ratelimit.SubjectKind]ratelimit.Limits{"user": {Requests: 10}}, Aggregate: ratelimit.Limits{Requests: -1}, EndpointLimits: map[string]int64{}})
		if err != nil {
			t.Fatal(err)
		}
		return en
	}
	a, b := mk(), mk()
	sub := ratelimit.Subject{Kind: "user", ID: "00000000-0000-4000-8000-000000000011", Workspace: wsA}
	route := &router.Route{Method: "GET", Pattern: "/v1/things", OperationID: "listThings"}
	for i := 0; i < 6; i++ {
		if _, err := a.Admit(bg, sub, route, 1); err != nil {
			t.Fatal(err)
		}
		a.Record(ratelimit.UsageEvent{Workspace: wsA, CredKind: "api_key", CredID: cred, Endpoint: "GET /v1/things", Cost: 1, Status: 200})
	}
	if err := a.Flush(bg); err != nil {
		t.Fatal(err)
	}
	admitted := 0
	for i := 0; i < 8; i++ {
		if _, err := b.Admit(bg, sub, route, 1); err == nil {
			admitted++
		}
	}
	if admitted != 4 {
		t.Fatalf("the second instance admitted %d, want 4 (10 shared, 6 used)", admitted)
	}
	if r := usageRows(t, e); len(r) != 1 || r[0].Requests != 6 {
		t.Fatalf("usage rows: %+v", r)
	}
}
