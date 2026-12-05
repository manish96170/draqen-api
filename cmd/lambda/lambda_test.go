package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const healthEvent = `{"version":"2.0","rawPath":"/v1/health","rawQueryString":"","headers":{"host":"x.execute-api.local"},
"requestContext":{"domainName":"x.execute-api.local","http":{"method":"GET","path":"/v1/health","protocol":"HTTP/1.1","sourceIp":"203.0.113.9"}}}`

func plan(t *testing.T, out *bytes.Buffer, in boot.Inputs) *boot.Plan {
	t.Helper()
	in.Out = out
	p, err := boot.NewPlan(in, db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func lambdaInputs() boot.Inputs {
	return boot.Inputs{Lookup: bootest.Env("AWS_LAMBDA_FUNCTION_NAME", "api", "DB_MODE", "pg", "DB_APP_DSN", bootest.DSN, "QUEUE_URLS_JSON", `{"events-sla":"https://q/x"}`),
		Options: bootest.Ports()}
}

func TestLambdaStartsWithAFakeConfigAndAnswersHealthWithoutADatabase(t *testing.T) {
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	rt := bootest.NewRuntime(t, cancel, healthEvent)
	start := time.Now()
	code := run(ctx, plan(t, &out, lambdaInputs()), func(k string) string {
		if k == "AWS_LAMBDA_RUNTIME_API" {
			return rt.Addr()
		}
		return ""
	}, rt.Client())
	if code != 0 {
		t.Fatalf("code %d: %s", code, out.String())
	}
	posted := rt.Posted()
	if len(posted) != 1 || !strings.HasPrefix(posted[0], "response ") {
		t.Fatalf("posted %q", posted)
	}
	var resp struct {
		StatusCode int    `json:"statusCode"`
		Body       string `json:"body"`
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(posted[0], "response ")), &resp); err != nil || resp.StatusCode != 200 || !strings.Contains(resp.Body, `"status":"ok"`) {
		t.Fatalf("response %+v %v", resp, err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("start to first answer took %v: nothing may dial the database", d)
	}
}

func TestLambdaReportsAStartFailureAsAnInitError(t *testing.T) {
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt := bootest.NewRuntime(t, cancel)
	in := lambdaInputs()
	in.Options = bootest.Ports()
	in.Options.FlagsSource = nil
	code := run(ctx, plan(t, &out, in), func(string) string { return rt.Addr() }, rt.Client())
	posted := rt.Posted()
	if code != 1 || len(posted) != 1 || !strings.HasPrefix(posted[0], "init-error ") || !strings.Contains(posted[0], "FlagsSource") {
		t.Fatalf("code %d posted %q", code, posted)
	}
}

func TestLambdaRefusesToRunOutsideLambda(t *testing.T) {
	var out bytes.Buffer
	if code := run(context.Background(), plan(t, &out, lambdaInputs()), func(string) string { return "" }, nil); code != 2 {
		t.Fatalf("code %d", code)
	}
}
