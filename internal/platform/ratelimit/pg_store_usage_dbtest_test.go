//go:build dbtest

package ratelimit_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

var cred = uuid.MustParse("00000000-0000-4000-8000-0000000000c1")

func urow(ws uuid.UUID, hour time.Time, req, cost int64, batch string) ratelimit.UsageRow {
	return ratelimit.UsageRow{Workspace: ws, Hour: hour, CredKind: "api_key", CredID: cred, Endpoint: "GET /x", Requests: req, Cost: cost, MaxCost: cost, Batch: batch}
}

// Integer columns: counters saturate in the database instead of failing (a wedged flush would be retried forever), bigint cost too; values
// the columns cannot hold, negative values and unknown kinds are refused before any write.
func TestUsageIntegerLimits(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	h := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	big := urow(wsA, h, math.MaxInt32-1, math.MaxInt64-1, "a")
	big.MaxCost = 7
	steps := []ratelimit.UsageRow{big, urow(wsA, h, 5, 5, "b")}
	for _, r := range steps {
		if err := s.AddUsage(bg, []ratelimit.UsageRow{r}); err != nil {
			t.Fatal(err)
		}
	}
	got := usageRows(t, e)
	if len(got) != 1 || got[0].Requests != math.MaxInt32 || got[0].Cost != math.MaxInt64 {
		t.Fatalf("counters must saturate: %+v", got)
	}
	bad := map[string]ratelimit.UsageRow{
		"negative": urow(wsA, h, -1, 0, "n"), "over int": urow(wsA, h, math.MaxInt32+1, 0, "o"), "nil workspace": urow(uuid.Nil, h, 1, 1, "z"),
		"kind": {Workspace: wsA, Hour: h, CredKind: "x", CredID: cred, Endpoint: "e", Batch: "k"},
	}
	for name, r := range bad {
		if err := s.AddUsage(bg, []ratelimit.UsageRow{r}); !errors.Is(err, ratelimit.ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
	if len(usageRows(t, e)) != 1 {
		t.Fatal("a refused row wrote")
	}
}

// One bad row refuses the whole call before any workspace commits; a reused batch id with other rows is refused; rows of one key sum and max.
func TestUsageBatchRules(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	h := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	if err := s.AddUsage(bg, []ratelimit.UsageRow{urow(wsA, h, 1, 1, "ok"), urow(wsB, h, -1, 0, "bad")}); err == nil || len(usageRows(t, e)) != 0 {
		t.Fatalf("a call with a bad row must write nothing: %v", err)
	}
	two := []ratelimit.UsageRow{urow(wsA, h, 2, 10, "u"), urow(wsA, h.Add(30*time.Minute), 3, 7, "u")}
	if err := s.AddUsage(bg, two); err != nil {
		t.Fatal(err)
	}
	if r := usageRows(t, e); len(r) != 1 || r[0].Requests != 5 || r[0].Cost != 17 || r[0].MaxCost != 10 {
		t.Fatalf("sum and max: %+v", r)
	}
	if err := s.AddUsage(bg, two); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if err := s.AddUsage(bg, []ratelimit.UsageRow{urow(wsA, h, 9, 9, "u")}); !errors.Is(err, ratelimit.ErrInvalid) {
		t.Fatalf("a reused batch id with other rows: %v", err)
	}
	if r := usageRows(t, e); len(r) != 1 || r[0].Requests != 5 {
		t.Fatalf("replay or reuse changed the row: %+v", r)
	}
}

// The hour is the UTC hour whatever zone the row's time or the session carries (an offset of 5:30 and a session zone of -3:30).
func TestUsageHourIsUTC(t *testing.T) {
	e := startPG(t)
	s, fp := e.store(t)
	fp.zone = "America/St_Johns"
	ist := time.FixedZone("x", 5*3600+1800)
	at := time.Date(2026, 3, 1, 10, 45, 0, 0, ist) // 05:15 UTC
	if err := s.AddUsage(bg, []ratelimit.UsageRow{urow(wsA, at, 1, 1, "z")}); err != nil {
		t.Fatal(err)
	}
	if r := usageRows(t, e); len(r) != 1 || !r[0].Hour.Equal(time.Date(2026, 3, 1, 5, 0, 0, 0, time.UTC)) {
		t.Fatalf("%+v", r)
	}
}

// Concurrent upserts of one key lose nothing; a foreign workspace's row is neither visible nor writable under another context (RLS, WITH CHECK).
func TestUsageConcurrencyAndRLS(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	h := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	noErr(t, parallel(30, func(i int) error { return s.AddUsage(bg, []ratelimit.UsageRow{urow(wsA, h, 1, 2, fmt.Sprint("c", i))}) }))
	if r := usageRows(t, e); len(r) != 1 || r[0].Requests != 30 || r[0].Cost != 60 {
		t.Fatalf("lost update: %+v", r)
	}
	d := e.open(t)
	var seen int64
	if err := d.WithTx(bg, db.TxOptions{Workspace: wsB}, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM api_usage_hourly`).Scan(&seen)
	}); err != nil || seen != 0 {
		t.Fatalf("workspace B saw %d rows: %v", seen, err)
	}
	err := d.WithTx(bg, db.TxOptions{Workspace: wsB}, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO api_usage_hourly (workspace_id, hour, credential_kind, credential_id, endpoint) VALUES ($1, $2, 'api_key', $3, 'x')`, wsA, h, cred)
		return err
	})
	if sqlState(err) != "42501" {
		t.Fatalf("a foreign insert: %v, want 42501", err)
	}
}
