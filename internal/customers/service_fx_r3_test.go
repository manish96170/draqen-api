package customers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func mustJSON(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}

func editRun(f *fakeFX, c uuid.UUID, ver int) jobs.Run {
	return jobs.Run{Workspace: wsRebase, Payload: mustJSON(RebasePayload{Mode: ModeEdit, CustomerID: c, CustomerVersion: ver, SettingsVersion: 1})}
}

func TestEditModeJobDoesNotScanTheWorkspace(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 5)
	tableOf(t, f, "USD", rates4)
	if err := rebaseJob(t, f, 0).Run(context.Background(), editRun(f, f.Custs[0].ID, 2)); err != nil {
		t.Fatal(err)
	}
	if len(f.Batches) != 0 || f.Locks() != 0 {
		t.Fatalf("scanned: %v shared locks %d", f.Batches, f.Locks())
	}
	for _, c := range f.Custs {
		if c.Touched != 0 {
			t.Fatal("wrote a row")
		}
	}
}

func TestEditModeTargetedPayloadsAndHealth(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 2)
	tableOf(t, f, "USD", rates4)
	id := f.Custs[0].ID
	j := rebaseJob(t, f, 0)
	_ = j.Run(context.Background(), editRun(f, id, 2))
	if len(f.Enqueued) != 1 || !strings.HasPrefix(f.Enqueued[0], DemandReconcileKind+"|") ||
		!strings.Contains(f.EnqPayload[0], `"trigger":"arr_change"`) || !strings.Contains(f.EnqPayload[0], id.String()) {
		t.Fatalf("health off: %v %v", f.Enqueued, f.EnqPayload)
	}
	f.Enqueued, f.EnqPayload, f.Health = nil, nil, true
	_ = j.Run(context.Background(), editRun(f, id, 3))
	if len(f.Enqueued) != 2 || !strings.HasPrefix(f.Enqueued[1], HealthRecomputeKind+"|") || !strings.Contains(f.EnqPayload[1], id.String()) {
		t.Fatalf("health on: %v", f.Enqueued)
	}
	for _, p := range f.EnqPayload {
		if strings.Contains(p, "arr_cents") || strings.Contains(p, "cents") {
			t.Fatalf("financial value in a payload: %s", p)
		}
	}
}

func TestEditModeOfADeletedCustomerDoesNothing(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 1)
	tableOf(t, f, "USD", rates4)
	f.Custs[0].Deleted = true
	if err := rebaseJob(t, f, 0).Run(context.Background(), editRun(f, f.Custs[0].ID, 2)); err != nil || len(f.Enqueued) != 0 {
		t.Fatalf("%v %v", err, f.Enqueued)
	}
	if err := rebaseJob(t, f, 0).Run(context.Background(), editRun(f, uuid.New(), 2)); err != nil || len(f.Enqueued) != 0 {
		t.Fatalf("missing: %v", err)
	}
}

func TestEditModeWithoutCustomerIsBad(t *testing.T) {
	f := newFakeFX("USD")
	r := jobs.Run{Workspace: wsRebase, Payload: mustJSON(RebasePayload{Mode: ModeEdit})}
	if err := rebaseJob(t, f, 0).Run(context.Background(), r); !errors.Is(err, ErrBadRebase) {
		t.Fatal(err)
	}
}

func TestClearingARRQueuesTheEditJob(t *testing.T) {
	f := newFakeFX("USD")
	tableOf(t, f, "USD", rates4)
	s := &Service{opt: Options{FX: f, Notifier: f, Enqueue: f.enqueue}}
	c := Customer{ID: uuid.New(), WorkspaceID: wsRebase, Version: 7}
	if err := s.rebase(context.Background(), &testkit.Tx{}, &c, true); err != nil {
		t.Fatal(err)
	}
	if len(f.Enqueued) != 1 || !strings.Contains(f.EnqPayload[0], `"mode":"edit"`) || c.ARRBaseCents != nil || c.ARRBaseFX != nil {
		t.Fatalf("%v %v", f.Enqueued, f.EnqPayload)
	}
}

// A running follow-up of an earlier trigger cannot swallow a later one: the keys name the logical trigger, and the kind is the serialization group.
func TestFollowUpKeysDifferPerTriggerAndShareAGroup(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 1)
	tableOf(t, f, "USD", rates4)
	id := f.Custs[0].ID
	j := rebaseJob(t, f, 0)
	_ = j.Run(context.Background(), editRun(f, id, 2))
	_ = j.Run(context.Background(), editRun(f, id, 3))
	if len(f.Enqueued) != 2 || f.Enqueued[0] == f.Enqueued[1] {
		t.Fatalf("%v", f.Enqueued)
	}
	if strings.Contains(f.Enqueued[0], f.Stored.Table.Version()) {
		t.Fatal("the key carries the content hash")
	}
	if f.EnqGroup[0] != DemandReconcileKind+":"+wsRebase.String() {
		t.Fatalf("group %q", f.EnqGroup[0])
	}
}

func TestWorkspaceFollowUpsAreFXChangeKeyedBySettingsVersion(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 1)
	tableOf(t, f, "USD", rates4)
	f.Stored.Version = 4
	_ = rebaseJob(t, f, 0).Run(context.Background(), jobs.Run{Workspace: wsRebase, Payload: payloadSV(f.Stored.Table.Version(), 4)})
	if len(f.Enqueued) != 1 || !strings.HasSuffix(f.Enqueued[0], ":"+RebaseDedupeKey(wsRebase, 4)) || !strings.Contains(f.EnqPayload[0], `"trigger":"fx_change"`) {
		t.Fatalf("%v %v", f.Enqueued, f.EnqPayload)
	}
}
