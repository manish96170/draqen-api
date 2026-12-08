package migrate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func upParams(t *testing.T, st store) UpParams {
	t.Helper()
	return UpParams{DSN: "x", Dir: writeTree(t), Release: "1.0.0",
		open: func(context.Context, string) (store, func(), error) { return st, func() {}, nil }}
}

func TestUpAppliesInOrderThenIsIdempotent(t *testing.T) {
	st := newFake()
	p := upParams(t, st)
	recs, err := Up(context.Background(), p)
	if err != nil || len(recs) != 4 || recs[0].Module != "platform" {
		t.Fatalf("%v %v", recs, err)
	}
	if again, err := Up(context.Background(), p); err != nil || len(again) != 0 {
		t.Fatalf("second run applied %v: %v", again, err)
	}
}

func TestUpRefusesBeforeConnectingAndWithoutARelease(t *testing.T) {
	opened := false
	p := UpParams{DSN: "", Dir: "x", Release: "1.0.0", open: func(context.Context, string) (store, func(), error) { opened = true; return nil, nil, nil }}
	if _, err := Up(context.Background(), p); !errors.Is(err, ErrNoDSN) || opened {
		t.Fatalf("%v opened=%v", err, opened)
	}
	p = upParams(t, newFake())
	p.Release = ""
	if _, err := Up(context.Background(), p); err == nil {
		t.Fatal("a missing release must fail")
	}
}

func TestUpFailureStopsAtTheFailedFileAndReportsNoDetail(t *testing.T) {
	st := newFake()
	st.failOn = 20260201000000
	recs, err := Up(context.Background(), upParams(t, st))
	if err == nil || len(recs) != 1 {
		t.Fatalf("%v %v", recs, err)
	}
	if got := Reason(err); !strings.Contains(got, "sqlstate 42601") {
		t.Fatal(got)
	}
}

func TestReasonKeepsOnlyFixedTexts(t *testing.T) {
	for _, e := range []error{ErrLockTimeout, ErrGate, ErrDirty, ErrRole} {
		if Reason(fmt.Errorf("wrapped host=secret: %w", e)) != e.Error() {
			t.Errorf("%v", e)
		}
	}
	if got := Reason(errors.New("password=hunter2")); strings.Contains(got, "hunter2") || Reason(nil) != "" {
		t.Fatal(got)
	}
}
