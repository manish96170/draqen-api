package devtool

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestContractMergeRunsTheTool(t *testing.T) {
	r := &fakeRunner{}
	env, _, _ := newEnv(t, r)
	if c := Main(context.Background(), env, []string{"contract", "merge", "--check"}); c != 0 {
		t.Fatalf("exit %d", c)
	}
	if c := Main(context.Background(), env, []string{"contract", "merge", "--dir", "d", "--out-dir", "o"}); c != 0 {
		t.Fatalf("exit %d", c)
	}
	want := []string{"go run ./tools/contract -dir contract -out contract/out -check", "go run ./tools/contract -dir d -out o"}
	got := r.lines()
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %v", got)
	}
}

func TestContractMergeFailureAndUsage(t *testing.T) {
	r := &fakeRunner{fail: func(Cmd) error { return errors.New("exit status 1") }}
	env, _, errb := newEnv(t, r)
	if c := Main(context.Background(), env, []string{"contract", "merge", "--check"}); c != ExitFail || !strings.Contains(errb.String(), "contract merge failed") {
		t.Fatalf("exit %d %s", c, errb.String())
	}
	for _, args := range [][]string{{"contract"}, {"contract", "lint"}, {"contract", "merge", "extra"}, {"contract", "merge", "--bogus"}} {
		if c := Main(context.Background(), env, args); c != ExitUsage {
			t.Fatalf("%v: exit %d", args, c)
		}
	}
}
