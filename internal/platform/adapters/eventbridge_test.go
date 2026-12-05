package adapters

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

type tickRec struct {
	name string
	due  time.Time
}

func (r *tickRec) Handle(_ context.Context, name string, due time.Time) error {
	r.name, r.due = name, due
	return nil
}

func TestTickPayload(t *testing.T) {
	var e TickEvent
	if err := json.Unmarshal([]byte(`{"tick":"tick-sla","due":"2026-12-05T12:00:00+02:00"}`), &e); err != nil {
		t.Fatal(err)
	}
	var r tickRec
	if err := TickHandler(&r)(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if r.name != "tick-sla" || !r.due.Equal(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)) || r.due.Location() != time.UTC {
		t.Fatalf("got %q %v", r.name, r.due)
	}
}

func TestTickRejects(t *testing.T) {
	var r tickRec
	for _, e := range []TickEvent{{}, {Tick: "t"}, {Tick: "t", Due: "yesterday"}, {Due: "2026-12-05T10:00:00Z"}} {
		if err := TickHandler(&r)(context.Background(), e); err == nil {
			t.Fatalf("%+v accepted", e)
		}
	}
	if r.name != "" {
		t.Fatal("the scheduler ran for an invalid event")
	}
}
