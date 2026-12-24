package customers

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func payloadSV(ver string, sv int) json.RawMessage {
	raw, _ := json.Marshal(RebasePayload{FXVersion: ver, SettingsVersion: sv})
	return raw
}

// P1-1: A, B, A: the job of the first A (settings version 1) finds the same CONTENT current at settings version 3 and still writes nothing.
func TestStaleByTheSettingsVersionEvenWhenTheContentIsBackToA(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 4)
	tableOf(t, f, "USD", rates4)
	f.Stored.Version = 3
	if err := rebaseJob(t, f, 0).Run(context.Background(), jobs.Run{Workspace: wsRebase, Payload: payloadSV(f.Stored.Table.Version(), 1)}); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.Custs {
		if c.Touched != 0 {
			t.Fatal("the job of settings version 1 wrote under version 3")
		}
	}
	if err := rebaseJob(t, f, 0).Run(context.Background(), jobs.Run{Workspace: wsRebase, Payload: payloadSV(f.Stored.Table.Version(), 3)}); err != nil {
		t.Fatal(err)
	}
	if f.live()[0].Touched != 1 {
		t.Fatal("the current job did not run")
	}
}

func TestRebaseDedupeKeyCarriesTheSettingsVersion(t *testing.T) {
	if RebaseDedupeKey(wsRebase, 1) == RebaseDedupeKey(wsRebase, 3) || !strings.Contains(RebaseDedupeKey(wsRebase, 3), ":3") {
		t.Fatal(RebaseDedupeKey(wsRebase, 1), RebaseDedupeKey(wsRebase, 3))
	}
}

// P1-2: one row whose conversion overflows int64 does not fail the batch: it keeps the stamp and a NULL base, is counted, and later rows finish.
func TestOverflowRowDoesNotBlockTheRebase(t *testing.T) {
	f := newFakeFX("USD")
	f.Custs = []*fakeCust{{ID: uuid.MustParse("10000000-0000-4000-8000-000000000001"), ARR: i64(math.MaxInt64), Cur: "EUR"},
		{ID: uuid.MustParse("10000000-0000-4000-8000-000000000002"), ARR: i64(900), Cur: "EUR"}}
	tableOf(t, f, "USD", map[string]string{"EUR": "0.00000001"})
	f.Stored.Table.Rates["EUR"], _ = ParseRate("0.00000001")
	var got int
	j := rebaseJob(t, f, 1)
	j.Report = func(n int) { got = n }
	if err := j.Run(context.Background(), jobs.Run{Workspace: wsRebase}); err != nil {
		t.Fatal(err)
	}
	if f.Custs[0].Base != nil || f.Custs[0].Ver == nil || f.Custs[1].Base == nil || got != 1 {
		t.Fatalf("%v %v %v unconvertible %d", f.Custs[0].Base, f.Custs[0].Ver, f.Custs[1].Base, got)
	}
	if len(f.Enqueued) == 0 {
		t.Fatal("the follow-ups were not queued")
	}
}

// P2-2: rows that are locked are skipped; when only locked rows remain the run ends with ErrRebaseRetryLater (no follow-ups), and a later run finishes.
func TestRebaseWithOnlyLockedRowsAsksToRetryLater(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 4)
	tableOf(t, f, "USD", rates4)
	f.Locked = map[uuid.UUID]bool{f.Custs[1].ID: true}
	j := rebaseJob(t, f, 0)
	err := j.Run(context.Background(), jobs.Run{Workspace: wsRebase})
	if !errors.Is(err, ErrRebaseRetryLater) || len(f.Enqueued) != 0 {
		t.Fatalf("%v %v", err, f.Enqueued)
	}
	if f.Custs[0].Ver == nil || f.Custs[1].Ver != nil {
		t.Fatal("the free rows must be done, the locked one skipped")
	}
	f.Locked = nil
	if err = j.Run(context.Background(), jobs.Run{Workspace: wsRebase}); err != nil || f.Custs[1].Ver == nil || len(f.Enqueued) == 0 {
		t.Fatalf("%v", err)
	}
}

func TestCheckFXSettingsVersions(t *testing.T) {
	if CheckFXSettingsVersions([]int{1, 2, 5}) != nil {
		t.Fatal("increasing")
	}
	for _, bad := range [][]int{{1, 1}, {2, 1}, {0}, {3, 4, 4}} {
		if CheckFXSettingsVersions(bad) == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

// P2-1: addenda F14-events.md line 28 lists an arr_cents/currency edit as a trigger of customer.arr_rebase (which then queues the follow-ups): the write
// path queues one, keyed by customer and its next version, in the transaction of the write; a clear of ARR queues none.
func TestArrEditQueuesARebaseKeyedByCustomerVersion(t *testing.T) {
	f := newFakeFX("USD")
	tableOf(t, f, "USD", map[string]string{"EUR": "0.9"})
	s := &Service{opt: Options{FX: f, Notifier: f, Enqueue: f.enqueue}}
	tx := &testkit.Tx{}
	eur, arr := "EUR", int64(100)
	c := Customer{ID: uuid.New(), WorkspaceID: wsRebase, ARRCents: &arr, Currency: &eur, Version: 4}
	if err := s.rebase(context.Background(), tx, &c, true); err != nil {
		t.Fatal(err)
	}
	if len(f.Enqueued) != 1 || !strings.HasPrefix(f.Enqueued[0], RebaseKind+"|"+RebaseKind+":"+wsRebase.String()+":c:"+c.ID.String()+":5") {
		t.Fatalf("%v", f.Enqueued)
	}
	c2 := Customer{ID: uuid.New(), WorkspaceID: wsRebase}
	_ = s.rebase(context.Background(), tx, &c2, true)
	if len(f.Enqueued) != 2 { // round 3: a CLEAR queues the edit-mode job too
		t.Fatalf("a cleared ARR must queue a rebase: %v", f.Enqueued)
	}
}
