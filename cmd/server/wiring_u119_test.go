package main

import (
	"context"
	"io"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/cmd/internal/bootest"
)

func flagsInputs(on bool) boot.Inputs {
	in := fakeInputs()
	in.Options.FlagsSource = nil
	if on {
		in.Lookup = bootest.Env("DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres", "FLAGS_SOURCE", "pg")
	}
	return in
}

// FLAGS_SOURCE=pg alone supplies the flags port: the server builds its App with the real source; without the switch it names the missing port.
func TestServerGetsItsFlagsSourceFromTheExplicitSwitch(t *testing.T) {
	p := fakePlan(t, io.Discard, flagsInputs(true))
	app, err := p.Build(context.Background())
	if err != nil {
		t.Fatalf("FLAGS_SOURCE=pg must satisfy the flags port: %v", err)
	}
	if app.Flags == nil {
		t.Fatal("no flags engine")
	}
	_ = boot.Flush(context.Background(), app)
	if _, err := fakePlan(t, io.Discard, flagsInputs(false)).Build(context.Background()); err == nil {
		t.Fatal("without the switch the port stays missing (fail closed)")
	}
}
