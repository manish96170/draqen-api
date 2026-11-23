package migrate

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

func newRunner(t *testing.T, st store, opt Options) *Runner {
	t.Helper()
	if opt.Release == "" {
		opt.Release = "1.0.0"
	}
	r, err := New(st, baseTree(), opt)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestUpAppliesInModuleOrderAndIsIdempotent(t *testing.T) {
	st := newFake()
	r := newRunner(t, st, Options{})
	done, err := r.Up(context.Background())
	if err != nil || len(done) != 4 {
		t.Fatalf("%v %v", done, err)
	}
	want := "apply platform@20260101000000,apply ident@20260201000000,apply issues@20260102000000,apply issues@20260301000000"
	if strings.Join(st.calls, ",") != want {
		t.Fatalf("order: %v", st.calls)
	}
	if again, err := r.Up(context.Background()); err != nil || len(again) != 0 {
		t.Fatalf("second run must apply nothing: %v %v", again, err)
	}
}

func TestOptionsFailClosed(t *testing.T) {
	for name, o := range map[string]Options{"zero": {}, "bad release": {Release: "a b"}, "one part": {Release: "1"}, "label": {Release: "release-candidate"}, "prefixed": {Release: "v1.0.0"}, "negative wait": {Release: "1.0.0", LockWait: -1}, "huge wait": {Release: "1.0.0", LockWait: 2 * time.Hour}} {
		if _, err := New(newFake(), baseTree(), o); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if _, err := New(nil, baseTree(), Options{Release: "1"}); err == nil {
		t.Error("nil store")
	}
}

func TestEditedFileAbortsBeforeAnyApply(t *testing.T) {
	st := newFake()
	if _, err := newRunner(t, st, Options{}).Up(context.Background()); err != nil {
		t.Fatal(err)
	}
	edited := baseTree()
	edited["platform/20260101000000_s.sql"].Data = append(edited["platform/20260101000000_s.sql"].Data, "SELECT 1;\n"...)
	edited["ident/20260228000000_new.sql"] = baseTree()["ident/20260201000000_a.sql"]
	r, err := New(st, edited, Options{Release: "1.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	n := len(st.calls)
	if _, err = r.Up(context.Background()); err == nil || !strings.Contains(err.Error(), "edited") || len(st.calls) != n {
		t.Fatalf("a checksum mismatch must abort without applying anything: %v", err)
	}
}

func TestFailureStopsAndLaterRunResumes(t *testing.T) {
	st := newFake()
	st.failOn = 20260201000000
	r := newRunner(t, st, Options{})
	done, err := r.Up(context.Background())
	var se *StepError
	if !errors.As(err, &se) || len(done) != 1 || strings.Contains(err.Error(), "CREATE") {
		t.Fatalf("%v %v", done, err)
	}
	st.failOn = 0
	if done, err = r.Up(context.Background()); err != nil || len(done) != 3 {
		t.Fatalf("%v %v", done, err)
	}
}

func TestNoTxDirtyBlocksUntilRepair(t *testing.T) {
	tr := baseTree()
	tr["issues/20260401000000_idx.sql"] = &fstest.MapFile{Data: []byte("-- +module: issues\n-- +phase: expand\n-- +notx\n-- +goose Up\nCREATE INDEX CONCURRENTLY IF NOT EXISTS i ON issues_t (id);\n")}
	st := newFake()
	r, _ := New(st, tr, Options{Release: "1.0.0"})
	st.failOn = 20260401000000
	if _, err := r.Up(context.Background()); err == nil {
		t.Fatal("expected failure")
	}
	if _, err := r.Up(context.Background()); !errors.Is(err, ErrDirty) {
		t.Fatalf("a dirty record must block: %v", err)
	}
	if rows, _ := r.Status(context.Background()); rows[len(rows)-1].State != "dirty" {
		t.Fatalf("%+v", rows)
	}
	st.failOn = 0
	fixed, err := r.Repair(context.Background())
	if err != nil || len(fixed) != 1 {
		t.Fatalf("%v %v", fixed, err)
	}
	if done, err := r.Up(context.Background()); err != nil || len(done) != 1 || done[0].Version != 20260401000000 {
		t.Fatalf("%v %v", done, err)
	}
	if fixed, _ = r.Repair(context.Background()); len(fixed) != 0 {
		t.Fatal("nothing left to repair")
	}
}

func TestConcurrentRunnersSerializeOnTheLock(t *testing.T) {
	st := newFake()
	st.hold = make(chan struct{})
	var wg sync.WaitGroup
	results := make([]int, 2)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			done, err := newRunner(t, st, Options{LockWait: 5 * time.Second}).Up(context.Background())
			if err != nil {
				t.Error(err)
			}
			results[i] = len(done)
		}()
	}
	time.Sleep(100 * time.Millisecond)
	close(st.hold)
	wg.Wait()
	if results[0]+results[1] != 4 {
		t.Fatalf("each file must run exactly once across both runners: %v", results)
	}
}

func TestLockWaitHasItsOwnDeadline(t *testing.T) {
	st := newFake()
	st.lk <- struct{}{}
	_, err := newRunner(t, st, Options{LockWait: 50 * time.Millisecond}).Up(context.Background())
	if !errors.Is(err, ErrLockTimeout) {
		t.Fatalf("%v", err)
	}
}
