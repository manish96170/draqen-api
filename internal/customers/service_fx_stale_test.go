package customers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func payloadOf(ver string) json.RawMessage {
	raw, _ := json.Marshal(RebasePayload{FXVersion: ver})
	return raw
}

var rates4 = map[string]string{"EUR": "0.9", "JPY": "150", "KWD": "0.3", "GBP": "0.8"}

// P1-2: a job queued for table A that runs after table B was saved writes nothing and queues nothing: the job of B owns both.
func TestStaleRebaseJobWritesNothing(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 6)
	tableOf(t, f, "USD", rates4)
	old := f.Stored.Table.Version()
	tableOf(t, f, "USD", map[string]string{"EUR": "0.5", "JPY": "150", "KWD": "0.3", "GBP": "0.8"})
	if err := rebaseJob(t, f, 0).Run(context.Background(), jobs.Run{Workspace: wsRebase, Payload: payloadOf(old)}); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.Custs {
		if c.Touched != 0 {
			t.Fatalf("the stale job wrote %s", c.ID)
		}
	}
	if len(f.Enqueued) != 0 || len(f.Notices) != 0 {
		t.Fatalf("the stale job queued %v / noticed %v", f.Enqueued, f.Notices)
	}
	if err := rebaseJob(t, f, 0).Run(context.Background(), jobs.Run{Workspace: wsRebase, Payload: payloadOf(f.Stored.Table.Version())}); err != nil {
		t.Fatal(err)
	}
	if len(f.live()) == 0 || f.live()[0].Touched != 1 {
		t.Fatal("the current job did not run")
	}
}

// P1-2: the table changes BETWEEN two batches of one run: the run stops at the next batch (the newer job owns the rest) and does not overwrite.
func TestRebaseStopsWhenTheTableChangesBetweenBatches(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 12)
	tableOf(t, f, "USD", rates4)
	first := f.Stored.Table.Version()
	f.afterApply = func() {
		tableOf(t, f, "USD", map[string]string{"EUR": "0.5", "JPY": "150", "KWD": "0.3", "GBP": "0.8"})
	}
	if err := rebaseJob(t, f, 5).Run(context.Background(), jobs.Run{Workspace: wsRebase, Payload: payloadOf(first)}); err != nil {
		t.Fatal(err)
	}
	touched := 0
	for _, c := range f.live() {
		touched += c.Touched
	}
	if touched != 5 {
		t.Fatalf("%d rows written, want only the first batch", touched)
	}
	if len(f.Enqueued) != 0 {
		t.Fatalf("follow-ups of the superseded version: %v", f.Enqueued)
	}
}

// P1-3: the final empty read and the follow-up enqueue are one transaction, under the shared FX lock taken in that same transaction.
func TestEmptyCheckAndFollowUpsShareOneTransaction(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 3)
	tableOf(t, f, "USD", rates4)
	if err := rebaseJob(t, f, 10).Run(context.Background(), jobs.Run{Workspace: wsRebase, Payload: payloadOf(f.Stored.Table.Version())}); err != nil {
		t.Fatal(err)
	}
	if len(f.EmptyAt) != 1 || len(f.EnqAt) != 1 || f.EmptyAt[0] != f.EnqAt[0] {
		t.Fatalf("empty read and enqueue in different transactions: %v %v", f.EmptyAt, f.EnqAt)
	}
	for _, q := range append(f.BatchAt, f.EmptyAt...) {
		held := false
		for _, s := range f.Shared {
			held = held || s == q
		}
		if !held {
			t.Fatal("a batch ran without the shared FX lock")
		}
	}
}

func TestFollowUpDedupeKeysCarryTheVersion(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 1)
	tableOf(t, f, "USD", rates4)
	j := rebaseJob(t, f, 0)
	_ = j.Run(context.Background(), jobs.Run{Workspace: wsRebase})
	tableOf(t, f, "USD", map[string]string{"EUR": "0.7", "JPY": "150", "KWD": "0.3", "GBP": "0.8"})
	f.Stored.Version = 2
	_ = j.Run(context.Background(), jobs.Run{Workspace: wsRebase})
	seen := map[string]bool{}
	for _, e := range f.Enqueued {
		if seen[e] {
			t.Fatalf("two versions share the key %s", e)
		}
		seen[e] = true
		if !strings.Contains(e, f.Stored.Table.Version()) && !strings.Contains(e, ":") {
			t.Fatal(e)
		}
	}
	if len(f.Enqueued) != 2 {
		t.Fatalf("%v", f.Enqueued)
	}
}
