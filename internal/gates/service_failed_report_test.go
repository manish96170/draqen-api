package gates_test

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/gates"
)

type fakeRunLog struct {
	got []gates.RunRef
	n   int
}

func (f *fakeRunLog) RecordGateFailure(_ context.Context, r gates.RunRef, _ string, fs []gates.GateFailure) error {
	f.got = append(f.got, r)
	f.n = len(fs)
	return nil
}

// Q10: a failed rule, git or macro run lands on its run log after the rollback; an interactive failure does not.
func TestQ10RunLogSeesNonInteractiveFailures(t *testing.T) {
	cases := map[string]struct {
		via  string
		run  *gates.RunRef
		want int
	}{
		"rule":             {"rule", &gates.RunRef{Kind: "rule", RunID: id("run")}, 1},
		"git":              {"git", &gates.RunRef{Kind: "git", RunID: id("run")}, 1},
		"macro":            {"macro", &gates.RunRef{Kind: "macro", RunID: id("run")}, 1},
		"rule without run": {"rule", nil, 0},
		"interactive":      {"ui", &gates.RunRef{Kind: "rule", RunID: id("run")}, 0},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			log := &fakeRunLog{}
			ch := change()
			ch.Via, ch.Run = tc.via, tc.run
			if err := (gates.Reporter{RunLog: log}).AfterRollback(bg, ch, failedOut(2, true)); err != nil {
				t.Fatal(err)
			}
			if len(log.got) != tc.want || (tc.want == 1 && (log.got[0] != *tc.run || log.n != 2)) {
				t.Fatalf("%+v", log)
			}
		})
	}
	log := &fakeRunLog{}
	ch := change()
	ch.Via, ch.Run = "rule", &gates.RunRef{Kind: "rule"}
	_ = (gates.Reporter{RunLog: log}).AfterRollback(bg, ch, &gates.Outcome{})
	if len(log.got) != 0 {
		t.Fatal("a passing change must not write the run log")
	}
}
