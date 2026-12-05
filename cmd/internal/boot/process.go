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

// Report writes one JSON log line to out (before obs is built, or when it failed) and returns the Failure it described. The line carries the
// class of err, its detail only when the repository wrote it (SafeError, ConfigError) and a correlation id; never the text of another error.
func Report(out io.Writer, msg string, err error) Failure {
	if out == nil {
		out = os.Stderr
	}
	rec := map[string]string{"level": "error", "msg": msg}
	var f Failure
	if err != nil {
		f = Describe(err)
		rec["error_class"], rec["detail"], rec["correlation_id"] = f.Class, f.Detail, f.ID
	}
	_ = json.NewEncoder(out).Encode(rec)
	return f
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
