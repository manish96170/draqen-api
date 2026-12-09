package migrate

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// partStore is the fake store of an owner connection: it also implements the partition step.
type partStore struct {
	*fakeStore
	runs   int
	at     time.Time
	budget time.Duration
	err    error
}

func (s *partStore) Partitions(_ context.Context, clk clock.Clock, budget time.Duration) (partitions.Result, error) {
	s.runs++
	s.at, s.budget = clk.Now(), budget
	s.log("partitions")
	return partitions.Result{Created: []string{"outbox_2027_01_01"}, Existing: 3}, s.err
}

func TestUpRunsThePartitionStepAfterTheFilesEvenWhenNothingIsPending(t *testing.T) {
	st := &partStore{fakeStore: newFake()}
	p := upParams(t, st)
	p.Clock, p.Budget = clock.Fake(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)), time.Minute
	if recs, err := Up(context.Background(), p); err != nil || len(recs) != 4 || st.runs != 1 {
		t.Fatalf("%v %v runs=%d", recs, err, st.runs)
	}
	if last := st.calls[len(st.calls)-1]; last != "partitions" || !st.at.Equal(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)) || st.budget != time.Minute {
		t.Fatalf("the step must come last with the given clock and budget: %v %v %v", st.calls, st.at, st.budget)
	}
	if recs, err := Up(context.Background(), p); err != nil || len(recs) != 0 || st.runs != 2 {
		t.Fatalf("a second run with nothing pending still extends the partitions: %v %v runs=%d", recs, err, st.runs)
	}
}

func TestUpFailsClosedWhenThePartitionStepFails(t *testing.T) {
	st := &partStore{fakeStore: newFake(), err: &partitions.Coded{Code: partitions.ErrBoundsMismatch.Code, Msg: "outbox_2026_12_24 exists"}}
	recs, err := Up(context.Background(), upParams(t, st))
	if !errors.Is(err, ErrPartitions) || !errors.Is(err, partitions.ErrBoundsMismatch) || len(recs) != 4 {
		t.Fatalf("%v %v", recs, err)
	}
	if got := Reason(err); !strings.Contains(got, "partition_step_failed") || !strings.Contains(got, "partition_bounds_mismatch") {
		t.Fatal(got)
	}
}

func TestUpDoesNotRunThePartitionStepAfterAFailedFile(t *testing.T) {
	st := &partStore{fakeStore: newFake()}
	st.failOn = 20260201000000
	if _, err := Up(context.Background(), upParams(t, st)); err == nil || errors.Is(err, ErrPartitions) || st.runs != 0 {
		t.Fatalf("%v runs=%d", err, st.runs)
	}
}

func TestUpSkipsAStoreWithoutPartitions(t *testing.T) {
	if _, err := Up(context.Background(), upParams(t, newFake())); err != nil {
		t.Fatal(err)
	}
}

func TestCLIPartitionsRunsOnlyThePartitionStep(t *testing.T) {
	st, out := &partStore{fakeStore: newFake()}, &bytes.Buffer{}
	c := cliFor(st, out, map[string]string{"DB_MIGRATE_DSN": "x"})
	if err := c.Run(context.Background(), []string{"partitions"}); err != nil || st.runs != 1 || len(st.calls) != 1 {
		t.Fatalf("%v runs=%d calls=%v", err, st.runs, st.calls)
	}
	if !strings.Contains(out.String(), "partitions created outbox_2027_01_01") || !strings.Contains(out.String(), "partitions existing 3") || !st.at.Equal(time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("%s %v", out, st.at)
	}
	st.err = errors.New("boom")
	if err := c.Run(context.Background(), []string{"partitions"}); !errors.Is(err, ErrPartitions) {
		t.Fatalf("a failed step must fail the command: %v", err)
	}
	if err := c.Run(context.Background(), []string{"partitions", "extra"}); !errors.Is(err, ErrUsage) {
		t.Fatalf("operands: %v", err)
	}
	if err := (CLI{Getenv: func(string) string { return "" }}).Run(context.Background(), []string{"partitions"}); !errors.Is(err, ErrNoDSN) {
		t.Fatalf("no DSN: %v", err)
	}
}
