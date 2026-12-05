package boot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"
)

const (
	// MaxResponse is the Lambda synchronous response limit (6 MiB, taken conservatively); a larger result is an invocation error.
	MaxResponse = 6 << 20
	// PostTimeout bounds each post to the Runtime API. The long-poll for the next invocation has no timeout: Lambda holds it for as long as it
	// likes, and a frozen environment must not see it fail.
	PostTimeout = 10 * time.Second
	// invocationFlushTimeout bounds the flush after one invocation.
	invocationFlushTimeout = 5 * time.Second
	traceEnv               = "_X_AMZN_TRACE_ID"
)

// Invoke handles one Lambda invocation payload.
type Invoke func(ctx context.Context, payload []byte) ([]byte, error)

// Typed adapts a typed handler (the adapters of U15) to Invoke: the payload is decoded into E and the result encoded as JSON.
func Typed[E, R any](h func(context.Context, E) (R, error)) Invoke {
	return func(ctx context.Context, payload []byte) ([]byte, error) {
		var ev E
		if err := json.Unmarshal(payload, &ev); err != nil {
			return nil, &SafeError{Class: "bad-event", Msg: "the event is not valid JSON for this function", Cause: err}
		}
		res, err := h(ctx, ev)
		if err != nil {
			return nil, err
		}
		return json.Marshal(res)
	}
}

// TypedErr is Typed for a handler that returns no result (the scheduler tick): success answers null.
func TypedErr[E any](h func(context.Context, E) error) Invoke {
	return Typed(func(ctx context.Context, e E) (any, error) { return nil, h(ctx, e) })
}

// Runtime is one function's connection to the Lambda Runtime API. API is AWS_LAMBDA_RUNTIME_API (host:port). Flush runs after every
// invocation (success, error and panic), before the result is posted, on a context that outlives the invocation deadline. Out receives the
// log lines. PostTimeout defaults to the package constant.
type Runtime struct {
	API         string
	Client      *http.Client
	Out         io.Writer
	Flush       func(context.Context)
	PostTimeout time.Duration
}

// RunLambda is the Lambda Runtime API loop (own client: the binary does not carry aws-lambda-go). It fetches an invocation, runs h under a
// context that ends at the invocation deadline, flushes, and posts the result or the error, until ctx ends. A panic of h is an invocation
// error, never a dead process. Neither an error text nor a panic value leaves the process: the Runtime API gets a class, a safe detail and a
// correlation id, and the same id is in the log line.
func RunLambda(ctx context.Context, rt Runtime, h Invoke) error {
	base := "http://" + rt.API + "/2018-06-01/runtime/"
	for ctx.Err() == nil {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"invocation/next", nil)
		if err != nil {
			return err
		}
		resp, err := rt.Client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return errors.New("boot: runtime API next failed")
		}
		payload, rerr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if ctx.Err() != nil {
			return nil
		}
		if rerr != nil || resp.StatusCode != http.StatusOK {
			return fmt.Errorf("boot: runtime API next: status %d", resp.StatusCode)
		}
		id := resp.Header.Get("Lambda-Runtime-Aws-Request-Id")
		out, herr := rt.invoke(ctx, h, payload, resp.Header.Get("Lambda-Runtime-Deadline-Ms"), resp.Header.Get("Lambda-Runtime-Trace-Id"))
		if herr != nil {
			f := Report(rt.Out, "invocation failed", herr)
			err = rt.post(ctx, base+"invocation/"+id+"/error", errorBody(f))
		} else {
			err = rt.post(ctx, base+"invocation/"+id+"/response", out)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (rt Runtime) invoke(ctx context.Context, h Invoke, payload []byte, deadlineMs, trace string) ([]byte, error) {
	if trace != "" {
		_ = os.Setenv(traceEnv, trace)
		defer func() { _ = os.Unsetenv(traceEnv) }()
	}
	if ms, perr := strconv.ParseInt(deadlineMs, 10, 64); perr == nil && ms > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, time.UnixMilli(ms))
		defer cancel()
	}
	out, err := call(ctx, h, payload)
	rt.flush(ctx)
	if err == nil && len(out) > MaxResponse {
		return nil, &SafeError{Class: "response-too-large", Msg: "the response exceeds the Lambda synchronous limit"}
	}
	return out, err
}

// call runs h; a panic becomes an error that does not carry the panic value.
func call(ctx context.Context, h Invoke, payload []byte) (out []byte, err error) {
	defer func() {
		if recover() != nil {
			out, err = nil, &SafeError{Class: "panic", Msg: "the handler panicked"}
		}
	}()
	return h(ctx, payload)
}

func (rt Runtime) flush(ctx context.Context) {
	if rt.Flush == nil {
		return
	}
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), invocationFlushTimeout)
	defer cancel()
	defer func() {
		if recover() != nil {
			Report(rt.Out, "invocation flush panicked", &SafeError{Class: "panic", Msg: "the flush panicked"})
		}
	}()
	rt.Flush(fctx)
}
