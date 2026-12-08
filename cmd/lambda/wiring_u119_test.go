package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/cmd/internal/bootest"
)

func TestLambdaGetsItsFlagsSourceFromTheExplicitSwitch(t *testing.T) {
	in := lambdaInputs()
	in.Options.FlagsSource = nil
	if _, err := plan(t, &bytes.Buffer{}, in).Build(context.Background()); err == nil {
		t.Fatal("without the switch the flags port stays missing (fail closed)")
	}
	in.Lookup = bootest.Env("AWS_LAMBDA_FUNCTION_NAME", "api", "DB_MODE", "pg", "DB_APP_DSN", bootest.DSN, "QUEUE_URLS_JSON", `{"events-sla":"https://q/x"}`, "FLAGS_SOURCE", "pg")
	app, err := plan(t, &bytes.Buffer{}, in).Build(context.Background())
	if err != nil {
		t.Fatalf("FLAGS_SOURCE=pg must satisfy the flags port: %v", err)
	}
	_ = boot.Flush(context.Background(), app)
}
