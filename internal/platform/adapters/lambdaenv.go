package adapters

import (
	"context"
	"strconv"
	"time"
)

// LambdaEnv is what a function reads from its execution environment; Getenv is injected (os.Getenv in a binary) so nothing here
// reads process state.
type LambdaEnv struct {
	InLambda     bool
	FunctionName string
	Version      string
	Region       string
	MemoryMB     int
}

// ReadLambdaEnv parses the AWS_LAMBDA_* variables. A missing or malformed memory size is 0.
func ReadLambdaEnv(getenv func(string) string) LambdaEnv {
	mem, _ := strconv.Atoi(getenv("AWS_LAMBDA_FUNCTION_MEMORY_SIZE"))
	return LambdaEnv{
		InLambda:     getenv("AWS_LAMBDA_RUNTIME_API") != "" || getenv("AWS_LAMBDA_FUNCTION_NAME") != "",
		FunctionName: getenv("AWS_LAMBDA_FUNCTION_NAME"),
		Version:      getenv("AWS_LAMBDA_FUNCTION_VERSION"),
		Region:       getenv("AWS_REGION"),
		MemoryMB:     max(mem, 0),
	}
}

// SafetyMargin is what an invocation keeps back for its own response and flush (F00 8.9: remaining Lambda time minus 2 s).
const SafetyMargin = 2 * time.Second

// WithMargin bounds ctx to its deadline minus margin. A context without a deadline is returned unchanged; expired reports a deadline that
// is already inside the margin, so the caller must not start new work.
func WithMargin(ctx context.Context, margin time.Duration, now time.Time) (_ context.Context, cancel context.CancelFunc, expired bool) {
	dl, ok := ctx.Deadline()
	if !ok {
		return ctx, func() {}, false
	}
	end := dl.Add(-margin)
	if !end.After(now) {
		return ctx, func() {}, true
	}
	c, cancel := context.WithDeadline(ctx, end)
	return c, cancel, false
}
