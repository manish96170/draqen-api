//go:build dbtest

package queue_test

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// job.* events are written for a kind with an event_kind (started, then failed when the row goes dead) and system.dlq_message_received
// for every dead row; a silent kind writes the dlq event only.
func TestJobEventsFollowEventKind(t *testing.T) {
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	ws := uuid.New()
	clk := newClock()
	q := queue.NewPostgresWith(d, clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1, OnLife: jobs.Lifecycle(d, clk)})
	ctx := events.WithDeps(context.Background(), events.Deps{Catalogue: jobCatalogue})
	for _, kind := range []string{"test.loud", "test.noop"} {
		if err := q.Publish(ctx, msg("jobs-bulk", kind, ws, `{}`)); err != nil {
			t.Fatal(err)
		}
	}
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go q.Subscribe(sctx, "jobs-bulk", func(context.Context, queue.Delivery) error { return queue.Permanent(errors.New("nope")) }, queue.SubOpts{Concurrency: 2})
	eventually(t, "both dead", func() bool { return count(t, admin, "state = 'dead'") == 2 })
	var got []string
	eventually(t, "events written", func() bool {
		got = got[:0]
		rows, err := admin.Query(context.Background(), `SELECT type FROM outbox WHERE workspace_id = $1`, ws)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			got = append(got, s)
		}
		return len(got) >= 4
	})
	sort.Strings(got)
	want := []string{"job.failed", "job.started", "system.dlq_message_received", "system.dlq_message_received"}
	if len(got) != len(want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("events %v, want %v", got, want)
		}
	}
}

func TestRolledBackEmitLeavesNoEvent(t *testing.T) {
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	clk := newClock()
	hook := jobs.Lifecycle(d, clk)
	ctx := events.WithDeps(context.Background(), events.Deps{Catalogue: func(string) (events.CatEvent, bool) { return events.CatEvent{}, false }})
	err := hook(ctx, queue.Life{Event: "dead", ID: uuid.New(), Queue: "jobs-bulk", Kind: "test.loud", Workspace: uuid.New()})
	if err == nil {
		t.Fatal("an emit refused by the catalogue must be reported, not swallowed")
	}
	var n int
	_ = admin.QueryRow(context.Background(), `SELECT count(*) FROM outbox`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d outbox rows after a failed emit", n)
	}
}
