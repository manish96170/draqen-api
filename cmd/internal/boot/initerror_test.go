package boot

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestStartPlanReportsAConfigFailureToInitErrorInLambda(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	api := bootest.NewRuntime(t, cancel)
	var out bytes.Buffer
	in := Inputs{Out: &out, Lookup: bootest.Env("AWS_LAMBDA_RUNTIME_API", api.Addr(), "QUEUE_MODE", sentinel)}
	pl, code := StartPlan(ctx, in, db.ProfileAPI, "lambda", api.Client())
	got := api.Posted()
	if pl != nil || code == 0 || len(got) != 1 || !strings.HasPrefix(got[0], "init-error ") {
		t.Fatalf("plan=%v code=%d posted=%q", pl, code, got)
	}
	for _, w := range []string{"DB_APP_DSN", "QUEUE_MODE", `"errorType":"config"`} {
		if !strings.Contains(got[0], w) {
			t.Errorf("init error lacks %q: %s", w, got[0])
		}
	}
	if strings.Contains(got[0]+out.String(), sentinel) {
		t.Errorf("a variable value leaked")
	}
}

func TestStartFailureOutsideLambdaOnlyLogs(t *testing.T) {
	var out bytes.Buffer
	in := Inputs{Out: &out, Lookup: bootest.Env()}
	if code := FailStart(context.Background(), in, nil, "x: invalid", errors.New(sentinel)); code == 0 {
		t.Fatal("must exit non-zero")
	}
	if strings.Contains(out.String(), sentinel) || !strings.Contains(out.String(), "correlation_id") {
		t.Errorf("%s", out.String())
	}
}

func TestReportToStderrNeverPrintsAnArbitraryErrorText(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = f
	defer func() { os.Stderr = old }()
	Report(nil, "boom", errors.New("dsn=postgres://u:"+sentinel+"@h/d"))
	b, _ := os.ReadFile(f.Name())
	if strings.Contains(string(b), sentinel) || !strings.Contains(string(b), `"error_class":"*errors.errorString"`) {
		t.Errorf("%s", b)
	}
}

func TestDescribeKeepsOnlyRepositoryText(t *testing.T) {
	w := &SafeError{Class: "x", Msg: "fixed", Cause: errors.New(sentinel)}
	if f := Describe(errors.Join(errors.New("other"), w)); f.Detail != "fixed" || f.ID == "" {
		t.Errorf("%+v", f)
	}
	first, second := Describe(errors.New("a")), Describe(errors.New("a"))
	if first.ID == second.ID {
		t.Error("correlation ids must differ")
	}
}
