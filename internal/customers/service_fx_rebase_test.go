package customers

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

var wsRebase = uuid.MustParse("00000000-0000-4000-8000-0000000000aa")

func rebaseJob(t *testing.T, f *fakeFX, batch int) *RebaseJob {
	t.Helper()
	j, err := NewRebaseJob(RebaseJob{DB: &testkit.DB{}, Store: f, FX: f, Notifier: f, Enqueue: f.enqueue, Batch: batch})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func seedFX(f *fakeFX, n int) {
	for i := 0; i < n; i++ {
		cur := []string{"USD", "EUR", "JPY", "KWD", "GBP"}[i%5]
		f.Custs = append(f.Custs, &fakeCust{ID: uuid.MustParse(fmt.Sprintf("10000000-0000-4000-8000-%012d", i)), ARR: i64(int64(10000 + i)), Cur: cur})
	}
	f.Custs = append(f.Custs, &fakeCust{ID: uuid.New()}) // no ARR: never read
}

func tableOf(t *testing.T, f *fakeFX, base string, rates map[string]string) {
	t.Helper()
	f.Stored = FXStored{Found: true, Table: mustTable(t, base, rates, "2026-12-01"), Version: 1}
}

func TestRebaseNewJobRejectsMissingPorts(t *testing.T) {
	if _, err := NewRebaseJob(RebaseJob{}); !errors.Is(err, ErrBadRebase) {
		t.Fatal(err)
	}
	f := newFakeFX("USD")
	if err := rebaseJob(t, f, 0).Run(context.Background(), jobs.Run{}); !errors.Is(err, ErrBadRebase) {
		t.Fatalf("no workspace: %v", err)
	}
}

func TestRebaseConvertsBatchesAndStampsTheVersion(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 23)
	tableOf(t, f, "USD", map[string]string{"EUR": "0.9", "JPY": "150"}) // KWD and GBP have no rate
	j := rebaseJob(t, f, 10)
	var progress []int
	if err := j.Run(context.Background(), jobs.Run{Workspace: wsRebase, Progress: func(d, _ int) { progress = append(progress, d) }}); err != nil {
		t.Fatal(err)
	}
	ver := f.Stored.Table.Version()
	for _, c := range f.live() {
		if c.Ver == nil || *c.Ver != ver {
			t.Fatalf("customer %s not stamped", c.ID)
		}
		switch c.Cur {
		case "USD":
			if c.Base == nil || *c.Base != *c.ARR {
				t.Errorf("USD identity: %v", c.Base)
			}
		case "EUR", "JPY":
			if c.Base == nil {
				t.Errorf("%s has a rate but no base", c.Cur)
			}
		default:
			if c.Base != nil {
				t.Errorf("%s has no rate: base must be NULL (RULE-56), got %d", c.Cur, *c.Base)
			}
		}
	}
	if want := []int{10, 10, 3, 0}; !equalInts(f.Batches, want) {
		t.Fatalf("batches %v, want %v", f.Batches, want)
	}
	if !equalInts(progress, []int{10, 20, 23}) {
		t.Fatalf("progress %v", progress)
	}
	for _, c := range f.Custs {
		if c.ARR == nil && (c.Ver != nil || c.Touched != 0) {
			t.Error("a customer without ARR was touched")
		}
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// RULE-57 / the unit's "idempotent": a second run at the same version reads and writes nothing.
func TestRebaseIsIdempotent(t *testing.T) {
	f := newFakeFX("USD")
	seedFX(f, 12)
	tableOf(t, f, "USD", map[string]string{"EUR": "0.9", "JPY": "150", "KWD": "0.3", "GBP": "0.8"})
	j := rebaseJob(t, f, 5)
	run := jobs.Run{Workspace: wsRebase}
	if err := j.Run(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	before := map[uuid.UUID]int{}
	for _, c := range f.Custs {
		before[c.ID] = c.Touched
	}
	f.Batches = nil
	if err := j.Run(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.Custs {
		if c.Touched != before[c.ID] {
			t.Fatalf("customer %s written again", c.ID)
		}
	}
	if !equalInts(f.Batches, []int{0}) {
		t.Fatalf("second run read %v", f.Batches)
	}
}

func (r *recReg) Register(k string, _ jobs.Func) { r.kinds = append(r.kinds, k) }
