package boot

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestSignalContextEndsOnSIGTERM(t *testing.T) {
	ctx, stop := SignalContext(context.Background())
	defer stop()
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("SIGTERM did not cancel the context")
	}
}

func TestReportWritesOneJSONLineWithoutValues(t *testing.T) {
	var b bytes.Buffer
	Report(&b, "start failed", errors.New("bootstrap: missing DB_APP_DSN"))
	got := b.String()
	if strings.Contains(got, "DB_APP_DSN") || !strings.Contains(got, `"error_class":"*errors.errorString"`) || !strings.Contains(got, `"msg":"start failed"`) {
		t.Errorf("%q", got)
	}
}

func TestInvocationFlushRunsUsageAndLimiterAndNeverPanics(t *testing.T) {
	p, err := NewPlan(Inputs{Lookup: bootest.Env("DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres"), Options: bootest.Ports()}, db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	app, err := p.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	InvocationFlush(app, &out)(context.Background()) // nothing buffered: no database work, no report
	if out.Len() != 0 {
		t.Errorf("an empty flush reported %q", out.String())
	}
	if err := Flush(context.Background(), app); err != nil {
		t.Errorf("Flush: %v", err)
	}
	if err := Flush(context.Background(), app); err != nil {
		t.Errorf("a second Flush must be safe: %v", err)
	}
}

func TestColdStartDialsNothingAndIsFast(t *testing.T) {
	in := Inputs{Lookup: bootest.Env("AWS_LAMBDA_FUNCTION_NAME", "api", "DB_MODE", "pg", "DB_APP_DSN", bootest.DSN, "QUEUE_URL_PREFIX", "https://q/"), Options: bootest.Ports()}
	start := time.Now()
	p, err := NewPlan(in, db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	app, err := p.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	_ = app.Close(context.Background())
	// The documented budget is 100 ms on arm64 Floci; that measurement is an open item. In process, with the DSN pointing at a closed port, a
	// build that dialled would not return in this time either.
	if took > 100*time.Millisecond {
		t.Errorf("plan and build took %v", took)
	}
	if !strings.Contains(strings.Join(p.Options.QueueNames, ","), "events-sla") {
		t.Error("the queue names of the route table must reach QUEUE_URL_PREFIX")
	}
}
