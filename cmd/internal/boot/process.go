package boot

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
)

// SignalContext returns ctx cancelled by SIGTERM or SIGINT: the start of the graceful flush.
func SignalContext(parent context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(parent, syscall.SIGTERM, os.Interrupt)
}

// Report writes one JSON log line to out (before obs is built, or when it failed). The error text is the one bootstrap already made safe:
// no DSN, no secret value.
func Report(out io.Writer, msg string, err error) {
	if out == nil {
		out = os.Stderr
	}
	rec := map[string]string{"level": "error", "msg": msg}
	if err != nil {
		rec["error"] = err.Error()
	}
	_ = json.NewEncoder(out).Encode(rec)
}

// InvocationFlush is the end-of-invocation flush of a Lambda function (RULE-31): usage rows, then the limiter deltas. A failure is
// reported and never fails the invocation. The limiter flushes only when its implementation offers Flush (the engine does).
func InvocationFlush(app *bootstrap.App, out io.Writer) func(context.Context) {
	return func(ctx context.Context) {
		if err := app.Usage.Flush(ctx); err != nil {
			Report(out, "usage flush failed", err)
		}
		if f, ok := app.Limiter.(interface{ Flush(context.Context) error }); ok {
			if err := f.Flush(ctx); err != nil {
				Report(out, "limiter flush failed", err)
			}
		}
	}
}
